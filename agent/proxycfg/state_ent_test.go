//go:build consulent
// +build consulent

package proxycfg

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/hashicorp/consul/acl"
	cachetype "github.com/hashicorp/consul/agent/cache-types"
	"github.com/hashicorp/consul/agent/consul/discoverychain"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/sdk/testutil"
)

func recordWatchesEnterprise(sc *stateConfig, wr *watchRecorder) {
	sc.dataSources.ExportingPartitions = typedWatchRecorder[*structs.ServiceSpecificRequest]{wr}
}

func genVerifyGatewayWatch_Enterprise(expectedDatacenter, expectedPartition string) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*structs.ServiceDumpRequest)
		require.True(t, ok)
		require.Equal(t, expectedDatacenter, reqReal.Datacenter)
		require.True(t, reqReal.UseServiceKind)
		require.Equal(t, structs.ServiceKindMeshGateway, reqReal.ServiceKind)
		require.Equal(t, structs.DefaultEnterpriseMetaInPartition(expectedPartition), &reqReal.EnterpriseMeta)
	}
}
func genVerifyExportsWatch(expectedPartition, expectedName string) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*structs.ServiceSpecificRequest)
		require.True(t, ok)
		require.Equal(t, expectedName, reqReal.ServiceName)
		require.Equal(t, expectedPartition, reqReal.Partition)
	}
}

func genVerifyLeafWatch_Enterprise(expectedService string, expectedNamespace string, expectedDatacenter string) verifyWatchRequest {
	return genVerifyLeafWatchWithDNSSANs_Enterprise(expectedService, expectedNamespace, expectedDatacenter, nil)
}

func genVerifyLeafWatchWithDNSSANs_Enterprise(expectedService, expectedNamespace, expectedDatacenter string, expectedDNSSANs []string) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*cachetype.ConnectCALeafRequest)
		require.True(t, ok)
		require.Equal(t, expectedDatacenter, reqReal.Datacenter)
		require.Equal(t, expectedService, reqReal.Service)
		require.Equal(t, expectedNamespace, reqReal.EnterpriseMeta.Namespace)
		require.ElementsMatch(t, expectedDNSSANs, reqReal.DNSSAN)
	}
}

func genVerifyIntentionWatch_Enterprise(expectedService string, expectedNamespace string, expectedDatacenter string, expectedPartition string) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*structs.ServiceSpecificRequest)
		require.True(t, ok)
		require.Equal(t, expectedDatacenter, reqReal.Datacenter)
		require.Equal(t, expectedNamespace, reqReal.Namespace)
		require.Equal(t, expectedService, reqReal.ServiceName)
		require.Equal(t, expectedPartition, reqReal.PartitionOrDefault())
	}
}

func genVerifyResolvedConfigWatch_Enterprise(expectedService string, expectedNamespace string, expectedDatacenter string) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*structs.ServiceConfigRequest)
		require.True(t, ok)
		require.Equal(t, expectedDatacenter, reqReal.Datacenter)
		require.Equal(t, expectedService, reqReal.Name)
		require.Equal(t, expectedNamespace, reqReal.EnterpriseMeta.Namespace)
	}
}

func genVerifyServiceSpecificRequest_Enterprise(expectedService, expectedFilter, expectedDatacenter string, entMeta acl.EnterpriseMeta, connect bool) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*structs.ServiceSpecificRequest)
		require.True(t, ok)
		require.Equal(t, expectedDatacenter, reqReal.Datacenter)
		require.Equal(t, expectedService, reqReal.ServiceName)
		require.True(t, entMeta.Matches(&reqReal.EnterpriseMeta), "invalid ent meta %+v expected %+v", entMeta, reqReal.EnterpriseMeta)
		require.Equal(t, expectedFilter, reqReal.QueryOptions.Filter)
		require.Equal(t, connect, reqReal.Connect)
	}
}

func genVerifyResolverWatch_Enterprise(expectedService, expectedNamespace, expectedDatacenter, expectedKind string) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*structs.ConfigEntryQuery)
		require.True(t, ok)
		require.Equal(t, expectedDatacenter, reqReal.Datacenter)
		require.Equal(t, expectedService, reqReal.Name)
		require.Equal(t, expectedKind, reqReal.Kind)
		require.Equal(t, expectedNamespace, reqReal.EnterpriseMeta.Namespace)
	}
}

func genVerifyConfigEntryWatch_Enterprise(expectedKind, expectedName, expectedNamespace, expectedDatacenter string) verifyWatchRequest {
	return func(t testing.TB, request any) {
		reqReal, ok := request.(*structs.ConfigEntryQuery)
		require.True(t, ok)
		require.Equal(t, expectedKind, reqReal.Kind)
		require.Equal(t, expectedName, reqReal.Name)
		require.Equal(t, expectedNamespace, reqReal.NamespaceOrDefault())
		require.Equal(t, expectedDatacenter, reqReal.Datacenter)
	}
}

// This test is mostly duplicate of TestState_WatchesAndUpdates but sets services in alternative namespaces
// to ensure that all the watches and snapshot modifications happen with the correct namespaces.
func TestState_WatchesAndUpdates_Enterprise(t *testing.T) {
	t.Parallel()

	indexedRoots, issuedCert := TestCerts(t)

	rootWatchEvent := func() UpdateEvent {
		return UpdateEvent{
			CorrelationID: rootsWatchID,
			Result:        indexedRoots,
			Err:           nil,
		}
	}
	queryOpts := structs.QueryOptions{
		Token: aclToken,
	}

	type verificationStage struct {
		requiredWatches map[string]verifyWatchRequest
		events          []UpdateEvent
		verifySnapshot  func(t testing.TB, snap *ConfigSnapshot)
	}

	type testCase struct {
		// the state to operate on. the logger, source, cache,
		// ctx and cancel fields will be filled in by the test
		ns       structs.NodeService
		sourceDC string
		stages   []verificationStage
	}

	newConnectProxyCase := func(meshGatewayProxyConfigValue structs.MeshGatewayMode, partition string) testCase {
		ns := structs.NodeService{
			Kind:           structs.ServiceKindConnectProxy,
			ID:             "web-sidecar-proxy",
			Service:        "web-sidecar-proxy",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo", Partition: partition},
			Address:        "10.0.1.1",
			Port:           443,
			Proxy: structs.ConnectProxyConfig{
				DestinationServiceName: "web",
				Upstreams: structs.Upstreams{
					structs.Upstream{
						DestinationType: structs.UpstreamDestTypePreparedQuery,
						DestinationName: "query",
						LocalBindPort:   10001,
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api",
						DestinationNamespace: "bar",
						LocalBindPort:        10002,
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api-failover-remote",
						DestinationNamespace: "bar",
						Datacenter:           "dc2",
						LocalBindPort:        10003,
						MeshGateway: structs.MeshGatewayConfig{
							Mode: structs.MeshGatewayModeRemote,
						},
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api-failover-local",
						DestinationNamespace: "bar",
						Datacenter:           "dc2",
						LocalBindPort:        10004,
						MeshGateway: structs.MeshGatewayConfig{
							Mode: structs.MeshGatewayModeLocal,
						},
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api-failover-direct",
						DestinationNamespace: "bar",
						Datacenter:           "dc2",
						LocalBindPort:        10005,
						MeshGateway: structs.MeshGatewayConfig{
							Mode: structs.MeshGatewayModeNone,
						},
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api-dc2",
						DestinationNamespace: "bar",
						LocalBindPort:        10006,
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api-west",
						DestinationNamespace: "default",
						DestinationPartition: "west",
						LocalBindPort:        10007,
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api-east",
						DestinationNamespace: "default",
						DestinationPartition: "east",
						LocalBindPort:        10008,
					},
					structs.Upstream{
						DestinationType:      structs.UpstreamDestTypeService,
						DestinationName:      "api-failover-to-peer",
						DestinationNamespace: "bar",
						LocalBindPort:        10009,
					},
				},
			},
		}

		if meshGatewayProxyConfigValue != structs.MeshGatewayModeDefault {
			for i := range ns.Proxy.Upstreams {
				if u := &ns.Proxy.Upstreams[i]; u.MeshGateway.Mode == structs.MeshGatewayModeDefault {
					u.MeshGateway.Mode = meshGatewayProxyConfigValue
				}
			}
		}
		stage0 := verificationStage{
			requiredWatches: map[string]verifyWatchRequest{
				intentionsWatchID: genVerifyIntentionWatch_Enterprise("web", "foo", "dc1", partition),
				meshConfigEntryID: genVerifyMeshConfigWatch("dc1"),
				fmt.Sprintf("discovery-chain:%s/bar/api", partition): genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api",
					EvaluateInDatacenter: "dc1",
					EvaluateInNamespace:  "bar",
					EvaluateInPartition:  partition,
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: meshGatewayProxyConfigValue,
					},
					QueryOptions: queryOpts,
				}),
				fmt.Sprintf("discovery-chain:%s/bar/api-failover-remote?dc=dc2", partition): genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api-failover-remote",
					EvaluateInDatacenter: "dc2",
					EvaluateInNamespace:  "bar",
					EvaluateInPartition:  partition,
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: structs.MeshGatewayModeRemote,
					},
					QueryOptions: queryOpts,
				}),
				fmt.Sprintf("discovery-chain:%s/bar/api-failover-local?dc=dc2", partition): genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api-failover-local",
					EvaluateInDatacenter: "dc2",
					EvaluateInNamespace:  "bar",
					EvaluateInPartition:  partition,
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: structs.MeshGatewayModeLocal,
					},
					QueryOptions: queryOpts,
				}),
				fmt.Sprintf("discovery-chain:%s/bar/api-failover-direct?dc=dc2", partition): genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api-failover-direct",
					EvaluateInDatacenter: "dc2",
					EvaluateInNamespace:  "bar",
					EvaluateInPartition:  partition,
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: structs.MeshGatewayModeNone,
					},
					QueryOptions: queryOpts,
				}),
				fmt.Sprintf("discovery-chain:%s/bar/api-dc2", partition): genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api-dc2",
					EvaluateInDatacenter: "dc1",
					EvaluateInNamespace:  "bar",
					EvaluateInPartition:  partition,
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: meshGatewayProxyConfigValue,
					},
					QueryOptions: queryOpts,
				}),
				"discovery-chain:west/default/api-west": genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api-west",
					EvaluateInDatacenter: "dc1",
					EvaluateInNamespace:  "default",
					EvaluateInPartition:  "west",
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: meshGatewayProxyConfigValue,
					},
					QueryOptions: queryOpts,
				}),
				"discovery-chain:east/default/api-east": genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api-east",
					EvaluateInDatacenter: "dc1",
					EvaluateInNamespace:  "default",
					EvaluateInPartition:  "east",
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: meshGatewayProxyConfigValue,
					},
					QueryOptions: queryOpts,
				}),
				fmt.Sprintf("discovery-chain:%s/bar/api-failover-to-peer", partition): genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
					Name:                 "api-failover-to-peer",
					EvaluateInNamespace:  "bar",
					EvaluateInDatacenter: "dc1",
					EvaluateInPartition:  partition,
					Datacenter:           "dc1",
					OverrideMeshGateway: structs.MeshGatewayConfig{
						Mode: meshGatewayProxyConfigValue,
					},
					QueryOptions: structs.QueryOptions{
						Token: aclToken,
					},
				}),
				"upstream:prepared_query:default/default/query": genVerifyPreparedQueryWatch("query", "dc1"),
				rootsWatchID: genVerifyDCSpecificWatch("dc1"),
				leafWatchID:  genVerifyLeafWatch_Enterprise("web", "foo", "dc1"),
			},
			events: []UpdateEvent{
				rootWatchEvent(),
				{
					CorrelationID: leafWatchID,
					Result:        issuedCert,
					Err:           nil,
				},
				{
					CorrelationID: intentionsWatchID,
					Result:        TestIntentions(),
					Err:           nil,
				},
				{
					CorrelationID: meshConfigEntryID,
					Result:        &structs.ConfigEntryResponse{},
				},
				{
					CorrelationID: fmt.Sprintf("discovery-chain:%s/bar/api", partition),
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api", "bar", partition, "dc1", "trustdomain.consul", func(req *discoverychain.CompileRequest) {
							req.OverrideMeshGateway.Mode = meshGatewayProxyConfigValue
						}, nil),
					},
					Err: nil,
				},
				{
					CorrelationID: fmt.Sprintf("discovery-chain:%s/bar/api-failover-remote?dc=dc2", partition),
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api-failover-remote", "bar", partition, "dc2", "trustdomain.consul", func(req *discoverychain.CompileRequest) {
							req.OverrideMeshGateway.Mode = structs.MeshGatewayModeRemote
						}, nil),
					},
					Err: nil,
				},
				{
					CorrelationID: fmt.Sprintf("discovery-chain:%s/bar/api-failover-local?dc=dc2", partition),
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api-failover-local", "bar", partition, "dc2", "trustdomain.consul", func(req *discoverychain.CompileRequest) {
							req.OverrideMeshGateway.Mode = structs.MeshGatewayModeLocal
						}, nil),
					},
					Err: nil,
				},
				{
					CorrelationID: fmt.Sprintf("discovery-chain:%s/bar/api-failover-direct?dc=dc2", partition),
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api-failover-direct", "bar", partition, "dc2", "trustdomain.consul", func(req *discoverychain.CompileRequest) {
							req.OverrideMeshGateway.Mode = structs.MeshGatewayModeNone
						}, nil),
					},
					Err: nil,
				},
				{
					CorrelationID: fmt.Sprintf("discovery-chain:%s/bar/api-dc2", partition),
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api-dc2", "bar", partition, "dc1", "trustdomain.consul", func(req *discoverychain.CompileRequest) {
							req.OverrideMeshGateway.Mode = meshGatewayProxyConfigValue
						}, discoChainSetWithEntries(&structs.ServiceResolverConfigEntry{
							Kind: structs.ServiceResolver,
							Name: "api-dc2",
							Redirect: &structs.ServiceResolverRedirect{
								Service:    "api",
								Namespace:  "bar",
								Datacenter: "dc2",
							},
							EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar", Partition: partition},
						})),
					},
					Err: nil,
				},
				{
					CorrelationID: "discovery-chain:west/default/api-west",
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api-west", "default", "west", "dc1", "trustdomain.consul", func(req *discoverychain.CompileRequest) {
							req.OverrideMeshGateway.Mode = meshGatewayProxyConfigValue
						}, nil),
					},
					Err: nil,
				},
				{
					CorrelationID: "discovery-chain:east/default/api-east",
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api-east", "default", "east", "dc1", "trustdomain.consul", func(req *discoverychain.CompileRequest) {
							req.OverrideMeshGateway.Mode = meshGatewayProxyConfigValue
						}, nil),
					},
					Err: nil,
				},
				{
					CorrelationID: fmt.Sprintf("discovery-chain:%s/bar/api-failover-to-peer", partition),
					Result: &structs.DiscoveryChainResponse{
						Chain: discoverychain.TestCompileConfigEntries(t, "api-failover-to-peer", "bar", partition, "dc1", "trustdomain.consul",
							func(req *discoverychain.CompileRequest) {
								req.OverrideMeshGateway.Mode = meshGatewayProxyConfigValue
							}, discoChainSetWithEntries(&structs.ServiceResolverConfigEntry{
								Kind: structs.ServiceResolver,
								Name: "api-failover-to-peer",
								Failover: map[string]structs.ServiceResolverFailover{
									"*": {
										Targets: []structs.ServiceResolverFailoverTarget{
											{Peer: "cluster-01", Namespace: "foo"},
										},
									},
								},
								EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar", Partition: partition},
							})),
					},
					Err: nil,
				},
			},
			verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
				require.True(t, snap.Valid())
				require.True(t, snap.MeshGateway.isEmpty())
				require.Equal(t, indexedRoots, snap.Roots)

				require.Equal(t, issuedCert, snap.ConnectProxy.Leaf)
				require.Len(t, snap.ConnectProxy.DiscoveryChain, 8, "%+v", snap.ConnectProxy.DiscoveryChain)
				require.Len(t, snap.ConnectProxy.WatchedUpstreams, 8, "%+v", snap.ConnectProxy.WatchedUpstreams)
				require.Len(t, snap.ConnectProxy.WatchedUpstreamEndpoints, 8, "%+v", snap.ConnectProxy.WatchedUpstreamEndpoints)
				require.Len(t, snap.ConnectProxy.WatchedGateways, 8, "%+v", snap.ConnectProxy.WatchedGateways)
				require.Len(t, snap.ConnectProxy.WatchedGatewayEndpoints, 8, "%+v", snap.ConnectProxy.WatchedGatewayEndpoints)

				require.Len(t, snap.ConnectProxy.WatchedServiceChecks, 0, "%+v", snap.ConnectProxy.WatchedServiceChecks)
				require.Len(t, snap.ConnectProxy.PreparedQueryEndpoints, 0, "%+v", snap.ConnectProxy.PreparedQueryEndpoints)
			},
		}

		barMeta := acl.EnterpriseMeta{Partition: partition, Namespace: "bar"}
		fooMeta := acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}
		westMeta := acl.EnterpriseMeta{Partition: "west", Namespace: "default"}
		eastMeta := acl.EnterpriseMeta{Partition: "east", Namespace: "default"}
		requiredWatches := map[string]verifyWatchRequest{
			fmt.Sprintf("upstream-target:api.bar.%s.dc1:%s/bar/api", partition, partition):                                        genVerifyServiceSpecificRequest_Enterprise("api", "", "dc1", barMeta, true),
			"upstream-target:api-west.default.west.dc1:west/default/api-west":                                                     genVerifyServiceSpecificRequest_Enterprise("api-west", "", "dc1", westMeta, true),
			"upstream-target:api-east.default.east.dc1:east/default/api-east":                                                     genVerifyServiceSpecificRequest_Enterprise("api-east", "", "dc1", eastMeta, true),
			fmt.Sprintf("upstream-target:api-failover-remote.bar.%s.dc2:%s/bar/api-failover-remote?dc=dc2", partition, partition): genVerifyServiceSpecificRequest_Enterprise("api-failover-remote", "", "dc2", barMeta, true),
			fmt.Sprintf("upstream-target:api-failover-local.bar.%s.dc2:%s/bar/api-failover-local?dc=dc2", partition, partition):   genVerifyServiceSpecificRequest_Enterprise("api-failover-local", "", "dc2", barMeta, true),
			fmt.Sprintf("upstream-target:api-failover-direct.bar.%s.dc2:%s/bar/api-failover-direct?dc=dc2", partition, partition): genVerifyServiceSpecificRequest_Enterprise("api-failover-direct", "", "dc2", barMeta, true),
			// Peering ignores the local partition and always assigns a value of "default" for discovery chain target ids, but keeps the namespace of the remote.
			upstreamPeerWatchIDPrefix + fmt.Sprintf("%s/foo/api-failover-to-peer?peer=cluster-01", partition): genVerifyServiceSpecificRequest_Enterprise("api-failover-to-peer", "", "dc1", fooMeta, true),
		}

		if partition == "default" {
			requiredWatches["mesh-gateway:dc2:default/bar/api-failover-remote?dc=dc2"] = genVerifyGatewayWatch_Enterprise("dc2", partition)
			requiredWatches["mesh-gateway:dc1:default/bar/api-failover-local?dc=dc2"] = genVerifyGatewayWatch_Enterprise("dc1", partition)
		} else {
			requiredWatches[fmt.Sprintf("mesh-gateway:%s.dc2:%s/bar/api-failover-remote?dc=dc2", partition, partition)] = genVerifyGatewayWatch_Enterprise("dc2", partition)
			requiredWatches[fmt.Sprintf("mesh-gateway:%s.dc1:%s/bar/api-failover-local?dc=dc2", partition, partition)] = genVerifyGatewayWatch_Enterprise("dc1", partition)
		}
		stage1 := verificationStage{
			requiredWatches: requiredWatches,
			verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
				require.True(t, snap.Valid())
				require.True(t, snap.MeshGateway.isEmpty())
				require.Equal(t, indexedRoots, snap.Roots)

				require.Equal(t, issuedCert, snap.ConnectProxy.Leaf)
				require.Len(t, snap.ConnectProxy.DiscoveryChain, 8, "%+v", snap.ConnectProxy.DiscoveryChain)
				require.Len(t, snap.ConnectProxy.WatchedUpstreams, 8, "%+v", snap.ConnectProxy.WatchedUpstreams)
				require.Len(t, snap.ConnectProxy.WatchedUpstreamEndpoints, 8, "%+v", snap.ConnectProxy.WatchedUpstreamEndpoints)
				require.Len(t, snap.ConnectProxy.WatchedGateways, 8, "%+v", snap.ConnectProxy.WatchedGateways)
				require.Len(t, snap.ConnectProxy.WatchedGatewayEndpoints, 8, "%+v", snap.ConnectProxy.WatchedGatewayEndpoints)

				require.Len(t, snap.ConnectProxy.WatchedServiceChecks, 0, "%+v", snap.ConnectProxy.WatchedServiceChecks)
				require.Len(t, snap.ConnectProxy.PreparedQueryEndpoints, 0, "%+v", snap.ConnectProxy.PreparedQueryEndpoints)
			},
		}

		if meshGatewayProxyConfigValue == structs.MeshGatewayModeLocal {
			if partition == "default" {
				stage1.requiredWatches["mesh-gateway:dc1:default/bar/api-dc2"] = genVerifyGatewayWatch_Enterprise("dc1", partition)
				stage1.requiredWatches["mesh-gateway:dc1:west/default/api-west"] = genVerifyGatewayWatch_Enterprise("dc1", partition)
				stage1.requiredWatches["mesh-gateway:dc1:east/default/api-east"] = genVerifyGatewayWatch_Enterprise("dc1", partition)
			} else {
				stage1.requiredWatches[fmt.Sprintf("mesh-gateway:%s.dc1:%s/bar/api-dc2", partition, partition)] = genVerifyGatewayWatch_Enterprise("dc1", partition)
				stage1.requiredWatches[fmt.Sprintf("mesh-gateway:%s.dc1:west/default/api-west", partition)] = genVerifyGatewayWatch_Enterprise("dc1", partition)
				stage1.requiredWatches[fmt.Sprintf("mesh-gateway:%s.dc1:east/default/api-east", partition)] = genVerifyGatewayWatch_Enterprise("dc1", partition)
			}
		}

		return testCase{
			ns:       ns,
			sourceDC: "dc1",
			stages:   []verificationStage{stage0, stage1},
		}
	}

	cases := map[string]testCase{
		"mesh-gateway-non-default-partition": {
			ns: structs.NodeService{
				Kind:           structs.ServiceKindMeshGateway,
				ID:             "mesh-gateway",
				Service:        "mesh-gateway",
				Address:        "10.0.1.1",
				Port:           443,
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
			},
			sourceDC: "dc1",
			stages: []verificationStage{
				{
					requiredWatches: map[string]verifyWatchRequest{
						serviceListWatchID:         genVerifyDCSpecificWatch("dc1"),
						rootsWatchID:               genVerifyDCSpecificWatch("dc1"),
						exportingPartitionsWatchID: genVerifyExportsWatch("ap1", "mesh-gateway"),
						exportedServiceListWatchID: genVerifyDCSpecificWatch("dc1"),
						// Datacenters are not watched by gateways in non-default partitions
						// datacentersWatchID:         verifyDatacentersWatch,
						meshConfigEntryID:          genVerifyMeshConfigWatch("dc1"),
						peeringTrustBundlesWatchID: genVerifyTrustBundleListWatchForMeshGateway("ap1"),
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.False(t, snap.Valid(), "gateway without root is not valid")
						require.True(t, snap.ConnectProxy.isEmpty())
					},
				},
			},
		},
		"mesh-gateway-default-partition": {
			ns: structs.NodeService{
				Kind:           structs.ServiceKindMeshGateway,
				ID:             "mesh-gateway",
				Service:        "mesh-gateway",
				Address:        "10.0.1.1",
				Port:           443,
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			sourceDC: "dc1",
			stages: []verificationStage{
				{
					requiredWatches: map[string]verifyWatchRequest{
						datacentersWatchID:         verifyDatacentersWatch,
						serviceListWatchID:         genVerifyDCSpecificWatch("dc1"),
						rootsWatchID:               genVerifyDCSpecificWatch("dc1"),
						exportingPartitionsWatchID: genVerifyExportsWatch("default", "mesh-gateway"),
						exportedServiceListWatchID: genVerifyDCSpecificWatch("dc1"),
						meshConfigEntryID:          genVerifyMeshConfigWatch("dc1"),
						peeringTrustBundlesWatchID: genVerifyTrustBundleListWatchForMeshGateway("default"),
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.False(t, snap.Valid(), "gateway without root is not valid")
						require.True(t, snap.ConnectProxy.isEmpty())
					},
				},
				{
					events: []UpdateEvent{
						rootWatchEvent(),
						{
							CorrelationID: serviceListWatchID,
							Result: &structs.IndexedServiceList{
								Services: make(structs.ServiceList, 0),
							},
							Err: nil,
						},
						{
							CorrelationID: exportedServiceListWatchID,
							Result: &structs.IndexedExportedServiceList{
								Services: nil,
							},
						},
						{
							CorrelationID: meshConfigEntryID,
							Result:        &structs.ConfigEntryResponse{},
						},
						{
							CorrelationID: peeringTrustBundlesWatchID,
							Result: &pbpeering.TrustBundleListByServiceResponse{
								Bundles: nil,
							},
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with roots and empty services is valid")
						require.True(t, snap.ConnectProxy.isEmpty())
						require.Equal(t, indexedRoots, snap.Roots)
						require.Empty(t, snap.MeshGateway.WatchedServices)
						require.True(t, snap.MeshGateway.WatchedServicesSet)
						require.Empty(t, snap.MeshGateway.WatchedGateways)
						require.Empty(t, snap.MeshGateway.ServiceGroups)
						require.Empty(t, snap.MeshGateway.ServiceResolvers)
						require.Empty(t, snap.MeshGateway.GatewayGroups)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						datacentersWatchID:         verifyDatacentersWatch,
						serviceListWatchID:         genVerifyDCSpecificWatch("dc1"),
						rootsWatchID:               genVerifyDCSpecificWatch("dc1"),
						exportingPartitionsWatchID: genVerifyExportsWatch("default", "mesh-gateway"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: exportingPartitionsWatchID,
							Result: &structs.IndexedPartitionNames{
								Partitions: []string{"ap1", "ap2", "default"},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid())
						require.Equal(t, indexedRoots, snap.Roots)
						require.Len(t, snap.MeshGateway.WatchedGateways, 2)
						require.Contains(t, snap.MeshGateway.WatchedGateways, "ap1.dc1")
						require.Contains(t, snap.MeshGateway.WatchedGateways, "ap2.dc1")
						require.Empty(t, snap.MeshGateway.WatchedServices)
						require.True(t, snap.MeshGateway.WatchedServicesSet)
						require.Empty(t, snap.MeshGateway.ServiceGroups)
						require.Empty(t, snap.MeshGateway.ServiceResolvers)
						require.Empty(t, snap.MeshGateway.GatewayGroups)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						datacentersWatchID:         verifyDatacentersWatch,
						serviceListWatchID:         genVerifyDCSpecificWatch("dc1"),
						rootsWatchID:               genVerifyDCSpecificWatch("dc1"),
						"mesh-gateway:ap1.dc1":     genVerifyGatewayWatch_Enterprise("dc1", "ap1"),
						"mesh-gateway:ap2.dc1":     genVerifyGatewayWatch_Enterprise("dc1", "ap2"),
						exportingPartitionsWatchID: genVerifyExportsWatch("default", "mesh-gateway"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: datacentersWatchID,
							Result:        &[]string{"dc1", "dc2"},
							Err:           nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid())
						require.Equal(t, indexedRoots, snap.Roots)
						require.Len(t, snap.MeshGateway.WatchedGateways, 3)
						require.Contains(t, snap.MeshGateway.WatchedGateways, "ap1.dc1")
						require.Contains(t, snap.MeshGateway.WatchedGateways, "ap2.dc1")
						require.Contains(t, snap.MeshGateway.WatchedGateways, "dc2")
						require.Empty(t, snap.MeshGateway.WatchedServices)
						require.True(t, snap.MeshGateway.WatchedServicesSet)
						require.Empty(t, snap.MeshGateway.ServiceGroups)
						require.Empty(t, snap.MeshGateway.ServiceResolvers)
						require.Empty(t, snap.MeshGateway.GatewayGroups)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						datacentersWatchID:         verifyDatacentersWatch,
						serviceListWatchID:         genVerifyDCSpecificWatch("dc1"),
						rootsWatchID:               genVerifyDCSpecificWatch("dc1"),
						"mesh-gateway:ap1.dc1":     genVerifyGatewayWatch_Enterprise("dc1", "ap1"),
						"mesh-gateway:ap2.dc1":     genVerifyGatewayWatch_Enterprise("dc1", "ap2"),
						"mesh-gateway:dc2":         genVerifyGatewayWatch_Enterprise("dc2", "default"),
						exportingPartitionsWatchID: genVerifyExportsWatch("default", "mesh-gateway"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: exportingPartitionsWatchID,
							Result: &structs.IndexedPartitionNames{
								// ap2 was not in the latest response, so it should no longer be watched
								Partitions: []string{"ap1"},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid())
						require.Equal(t, indexedRoots, snap.Roots)
						require.Empty(t, snap.MeshGateway.WatchedServices)
						require.True(t, snap.MeshGateway.WatchedServicesSet)
						require.Empty(t, snap.MeshGateway.ServiceGroups)
						require.Empty(t, snap.MeshGateway.ServiceResolvers)
						require.Empty(t, snap.MeshGateway.GatewayGroups)
						require.Len(t, snap.MeshGateway.WatchedGateways, 2)
						require.Contains(t, snap.MeshGateway.WatchedGateways, "ap1.dc1")
						require.Contains(t, snap.MeshGateway.WatchedGateways, "dc2")
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						datacentersWatchID:         verifyDatacentersWatch,
						serviceListWatchID:         genVerifyDCSpecificWatch("dc1"),
						rootsWatchID:               genVerifyDCSpecificWatch("dc1"),
						"mesh-gateway:ap1.dc1":     genVerifyGatewayWatch_Enterprise("dc1", "ap1"),
						"mesh-gateway:dc2":         genVerifyGatewayWatch_Enterprise("dc2", "default"),
						exportingPartitionsWatchID: genVerifyExportsWatch("default", "mesh-gateway"),
					},
				},
			},
		},
		"connect-proxy": newConnectProxyCase(structs.MeshGatewayModeDefault, "default"),
		"connect-proxy-mesh-gateway-local-default-partition":     newConnectProxyCase(structs.MeshGatewayModeLocal, "default"),
		"connect-proxy-mesh-gateway-local-non-default-partition": newConnectProxyCase(structs.MeshGatewayModeLocal, "test-partition"),
		"transparent-proxy-handle-update": {
			ns: structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "api-proxy",
				Service: "api-proxy",
				Address: "10.0.1.1",
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "api",
					Mode:                   structs.ProxyModeTransparent,
					Upstreams: structs.Upstreams{
						{
							CentrallyConfigured:  true,
							DestinationName:      structs.WildcardSpecifier,
							DestinationNamespace: structs.WildcardSpecifier,
							Config: map[string]interface{}{
								"connect_timeout_ms": 6000,
							},
							MeshGateway: structs.MeshGatewayConfig{Mode: structs.MeshGatewayModeRemote},
						},
					},
				},
			},
			sourceDC: "dc1",
			stages: []verificationStage{
				// Empty on initialization
				{
					requiredWatches: map[string]verifyWatchRequest{
						intentionsWatchID:    genVerifyIntentionWatch("api", "dc1"),
						intentionUpstreamsID: genVerifyServiceSpecificRequest("api", "", "dc1", false),
						meshConfigEntryID:    genVerifyMeshConfigWatch("dc1"),
						rootsWatchID:         genVerifyDCSpecificWatch("dc1"),
						leafWatchID:          genVerifyLeafWatch("api", "dc1"),
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.False(t, snap.Valid(), "proxy without roots/leaf/intentions is not valid")
						require.True(t, snap.MeshGateway.isEmpty())
						require.True(t, snap.IngressGateway.isEmpty())
						require.True(t, snap.TerminatingGateway.isEmpty())

						// Centrally configured upstream defaults should be stored so that upstreams from intentions can inherit them
						require.Len(t, snap.ConnectProxy.UpstreamConfig, 1)

						wc := structs.NewServiceName(structs.WildcardSpecifier, structs.WildcardEnterpriseMetaInDefaultPartition())
						wcUID := NewUpstreamIDFromServiceName(wc)
						require.Contains(t, snap.ConnectProxy.UpstreamConfig, wcUID)
					},
				},
				// Valid snapshot after roots, leaf, and intentions
				{
					events: []UpdateEvent{
						rootWatchEvent(),
						{
							CorrelationID: leafWatchID,
							Result:        issuedCert,
							Err:           nil,
						},
						{
							CorrelationID: intentionsWatchID,
							Result:        TestIntentions(),
							Err:           nil,
						},
						{
							CorrelationID: meshConfigEntryID,
							Result: &structs.ConfigEntryResponse{
								Entry: &structs.MeshConfigEntry{
									TransparentProxy: structs.TransparentProxyMeshConfig{},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "proxy with roots/leaf/intentions is valid")
						require.Equal(t, indexedRoots, snap.Roots)
						require.Equal(t, issuedCert, snap.Leaf())
						require.Equal(t, TestIntentions(), snap.ConnectProxy.Intentions)
						require.True(t, snap.MeshGateway.isEmpty())
						require.True(t, snap.IngressGateway.isEmpty())
						require.True(t, snap.TerminatingGateway.isEmpty())
						require.True(t, snap.ConnectProxy.MeshConfigSet)
						require.NotNil(t, snap.ConnectProxy.MeshConfig)
					},
				},
				// Receiving an intention should lead to spinning up a discovery chain watch
				{
					requiredWatches: map[string]verifyWatchRequest{
						intentionsWatchID:    genVerifyIntentionWatch("api", "dc1"),
						intentionUpstreamsID: genVerifyServiceSpecificRequest("api", "", "dc1", false),
						rootsWatchID:         genVerifyDCSpecificWatch("dc1"),
						leafWatchID:          genVerifyLeafWatch("api", "dc1"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: intentionUpstreamsID,
							Result: &structs.IndexedServiceList{
								Services: structs.ServiceList{
									structs.NewServiceName("db", &acl.EnterpriseMeta{
										Partition: "ap1",
										Namespace: "default",
									}),
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "should still be valid")

						dbAp1 := structs.NewServiceName("db", &acl.EnterpriseMeta{
							Partition: "ap1",
							Namespace: "default",
						})
						dbAp1UID := NewUpstreamIDFromServiceName(dbAp1)
						require.Equal(t, map[UpstreamID]struct{}{dbAp1UID: {}}, snap.ConnectProxy.IntentionUpstreams)

						// Should start watch for db's chain
						require.Contains(t, snap.ConnectProxy.WatchedDiscoveryChains, UID("ap1/default/db"))

						// Should not have results yet
						require.Empty(t, snap.ConnectProxy.DiscoveryChain)

						require.Len(t, snap.ConnectProxy.UpstreamConfig, 2)
						cfg, ok := snap.ConnectProxy.UpstreamConfig[UID("ap1/default/db")]
						require.True(t, ok)

						// Upstream config should have been inherited from defaults under wildcard key
						require.Equal(t, cfg.Config["connect_timeout_ms"], 6000)
					},
				},
				// Discovery chain updates should be stored
				{
					requiredWatches: map[string]verifyWatchRequest{
						"discovery-chain:ap1/default/db": genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
							Name:                   "db",
							EvaluateInDatacenter:   "dc1",
							EvaluateInNamespace:    "default",
							EvaluateInPartition:    "ap1",
							Datacenter:             "dc1",
							OverrideConnectTimeout: 6 * time.Second,
							OverrideMeshGateway:    structs.MeshGatewayConfig{Mode: structs.MeshGatewayModeRemote},
							QueryOptions:           queryOpts,
						}),
					},
					events: []UpdateEvent{
						{
							CorrelationID: "discovery-chain:ap1/default/db",
							Result: &structs.DiscoveryChainResponse{
								Chain: discoverychain.TestCompileConfigEntries(t, "db", "default", "ap1", "dc1", "trustdomain.consul", nil, nil),
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.Len(t, snap.ConnectProxy.WatchedUpstreams, 1)
						require.Len(t, snap.ConnectProxy.WatchedUpstreams[UID("ap1/default/db")], 1)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						"upstream-target:db.default.ap1.dc1:ap1/default/db": genVerifyServiceSpecificRequest("db", "", "dc1", true),
					},
					events: []UpdateEvent{
						{
							CorrelationID: "upstream-target:db.default.ap1.dc1:ap1/default/db",
							Result: &structs.IndexedCheckServiceNodes{
								Nodes: structs.CheckServiceNodes{
									{
										Node: &structs.Node{
											Node:      "node1",
											Address:   "10.0.0.1",
											Partition: "ap1",
										},
										Service: &structs.NodeService{
											Kind:    structs.ServiceKindConnectProxy,
											ID:      "db-sidecar-proxy",
											Service: "db-sidecar-proxy",
											Address: "10.10.10.10",
											EnterpriseMeta: acl.EnterpriseMeta{
												Partition: "ap1",
											},
											TaggedAddresses: map[string]structs.ServiceAddress{
												structs.TaggedAddressWAN:     {Address: "17.5.7.8"},
												structs.TaggedAddressWANIPv6: {Address: "2607:f0d0:1002:51::4"},
											},
											Proxy: structs.ConnectProxyConfig{
												DestinationServiceName: "db",
												TransparentProxy: structs.TransparentProxyConfig{
													DialedDirectly: true,
												},
											},
										},
									},
									{
										Node: &structs.Node{
											Node:      "node2",
											Address:   "10.0.0.2",
											Partition: "ap1",
										},
										Service: &structs.NodeService{
											Kind:    structs.ServiceKindConnectProxy,
											ID:      "db-sidecar-proxy2",
											Service: "db-sidecar-proxy",
											EnterpriseMeta: acl.EnterpriseMeta{
												Partition: "ap1",
											},
											Proxy: structs.ConnectProxyConfig{
												DestinationServiceName: "db",
												TransparentProxy: structs.TransparentProxyConfig{
													DialedDirectly: true,
												},
											},
										},
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.Len(t, snap.ConnectProxy.WatchedUpstreamEndpoints, 1)
						require.Contains(t, snap.ConnectProxy.WatchedUpstreamEndpoints, UID("ap1/default/db"))
						require.Len(t, snap.ConnectProxy.WatchedUpstreamEndpoints[UID("ap1/default/db")], 1)
						require.Contains(t, snap.ConnectProxy.WatchedUpstreamEndpoints[UID("ap1/default/db")], "db.default.ap1.dc1")
						require.Equal(t, snap.ConnectProxy.WatchedUpstreamEndpoints[UID("ap1/default/db")]["db.default.ap1.dc1"],
							structs.CheckServiceNodes{
								{
									Node: &structs.Node{
										Node:      "node1",
										Address:   "10.0.0.1",
										Partition: "ap1",
									},
									Service: &structs.NodeService{
										Kind:    structs.ServiceKindConnectProxy,
										ID:      "db-sidecar-proxy",
										Service: "db-sidecar-proxy",
										Address: "10.10.10.10",
										EnterpriseMeta: acl.EnterpriseMeta{
											Partition: "ap1",
										},
										TaggedAddresses: map[string]structs.ServiceAddress{
											structs.TaggedAddressWAN:     {Address: "17.5.7.8"},
											structs.TaggedAddressWANIPv6: {Address: "2607:f0d0:1002:51::4"},
										},
										Proxy: structs.ConnectProxyConfig{
											DestinationServiceName: "db",
											TransparentProxy: structs.TransparentProxyConfig{
												DialedDirectly: true,
											},
										},
									},
								},
								{
									Node: &structs.Node{
										Node:      "node2",
										Address:   "10.0.0.2",
										Partition: "ap1",
									},
									Service: &structs.NodeService{
										Kind:    structs.ServiceKindConnectProxy,
										ID:      "db-sidecar-proxy2",
										Service: "db-sidecar-proxy",
										EnterpriseMeta: acl.EnterpriseMeta{
											Partition: "ap1",
										},
										Proxy: structs.ConnectProxyConfig{
											DestinationServiceName: "db",
											TransparentProxy: structs.TransparentProxyConfig{
												DialedDirectly: true,
											},
										},
									},
								},
							},
						)
						require.Equal(t, snap.ConnectProxy.PassthroughUpstreams, map[UpstreamID]map[string]map[string]struct{}{
							UID("ap1/default/db"): {
								"db.default.ap1.dc1": map[string]struct{}{
									"17.5.7.8": {},
									"10.0.0.2": {},
								},
							},
						})
					},
				},
				// Discovery chain updates should be stored
				{
					requiredWatches: map[string]verifyWatchRequest{
						"discovery-chain:ap1/default/db": genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
							Name:                   "db",
							EvaluateInDatacenter:   "dc1",
							EvaluateInNamespace:    "default",
							EvaluateInPartition:    "ap1",
							Datacenter:             "dc1",
							OverrideConnectTimeout: 6 * time.Second,
							OverrideMeshGateway:    structs.MeshGatewayConfig{Mode: structs.MeshGatewayModeRemote},
							QueryOptions:           queryOpts,
						}),
					},
					events: []UpdateEvent{
						{
							CorrelationID: "discovery-chain:ap1/default/db",
							Result: &structs.DiscoveryChainResponse{
								Chain: discoverychain.TestCompileConfigEntries(t, "db", "default", "ap1", "dc1", "trustdomain.consul", nil,
									discoChainSetWithEntries(&structs.ServiceResolverConfigEntry{
										Kind: structs.ServiceResolver,
										Name: "db",
										EnterpriseMeta: acl.EnterpriseMeta{
											Partition: "ap1",
										},
										Redirect: &structs.ServiceResolverRedirect{
											Service: "mysql",
										},
									})),
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.Len(t, snap.ConnectProxy.WatchedUpstreams, 1)
						require.Len(t, snap.ConnectProxy.WatchedUpstreams[UID("ap1/default/db")], 2)

						// In transparent mode we watch the upstream's endpoints even if the upstream is not a target of its chain.
						// This will happen in cases like redirects.
						require.Contains(t, snap.ConnectProxy.WatchedUpstreams[UID("ap1/default/db")], "db.default.ap1.dc1")
						require.Contains(t, snap.ConnectProxy.WatchedUpstreams[UID("ap1/default/db")], "mysql.default.ap1.dc1")
					},
				},
				// Empty list of upstreams should clean everything up
				{
					requiredWatches: map[string]verifyWatchRequest{
						intentionsWatchID:    genVerifyIntentionWatch("api", "dc1"),
						intentionUpstreamsID: genVerifyServiceSpecificRequest("api", "", "dc1", false),
						rootsWatchID:         genVerifyDCSpecificWatch("dc1"),
						leafWatchID:          genVerifyLeafWatch("api", "dc1"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: intentionUpstreamsID,
							Result: &structs.IndexedServiceList{
								Services: structs.ServiceList{},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "should still be valid")

						// Empty intention upstreams leads to cancelling all associated watches
						require.Empty(t, snap.ConnectProxy.WatchedDiscoveryChains)
						require.Empty(t, snap.ConnectProxy.WatchedUpstreams)
						require.Empty(t, snap.ConnectProxy.WatchedUpstreamEndpoints)
						require.Empty(t, snap.ConnectProxy.WatchedGateways)
						require.Empty(t, snap.ConnectProxy.WatchedGatewayEndpoints)
						require.Empty(t, snap.ConnectProxy.DiscoveryChain)
						require.Empty(t, snap.ConnectProxy.IntentionUpstreams)
					},
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			proxyID := ProxyID{ServiceID: tc.ns.CompoundServiceID()}

			sc := stateConfig{
				logger: testutil.Logger(t),
				source: &structs.QuerySource{
					Datacenter: tc.sourceDC,
				},
				dnsConfig: DNSConfig{
					Domain:    "consul.",
					AltDomain: "alt.consul.",
				},
			}
			wr := recordWatches(&sc)

			state, err := newState(proxyID, &tc.ns, testSource, "", sc, rate.NewLimiter(rate.Inf, 0))

			// verify building the initial state worked
			require.NoError(t, err)
			require.NotNil(t, state)

			// setup the ctx as initWatches expects this to be there
			var ctx context.Context
			ctx, state.cancel = context.WithCancel(context.Background())

			// ensure the initial watch setup did not error
			snap, err := state.handler.initialize(ctx)
			require.NoError(t, err)

			//--------------------------------------------------------------------
			//
			// All the nested subtests here are to make failures easier to
			// correlate back with the test table
			//
			//--------------------------------------------------------------------

			for idx, stage := range tc.stages {
				require.True(t, t.Run(fmt.Sprintf("stage-%d", idx), func(t *testing.T) {
					for correlationId, verifier := range stage.requiredWatches {
						require.True(t, t.Run(correlationId, func(t *testing.T) {
							wr.verify(t, correlationId, verifier)
						}))
					}

					// the state is not currently executing the run method in a goroutine
					// therefore we just tell it about the updates
					for eveIdx, event := range stage.events {
						require.True(t, t.Run(fmt.Sprintf("update-%d", eveIdx), func(t *testing.T) {
							require.NoError(t, state.handler.handleUpdate(ctx, event, &snap))
						}))
					}

					// verify the snapshot
					if stage.verifySnapshot != nil {
						stage.verifySnapshot(t, &snap)
					}
				}))
			}
		})
	}
}

func TestState_Gateway_WatchesAndUpdates_Namespaces(t *testing.T) {
	indexedRoots, issuedCert := TestCerts(t)

	rootWatchEvent := func() UpdateEvent {
		return UpdateEvent{
			CorrelationID: rootsWatchID,
			Result:        indexedRoots,
			Err:           nil,
		}
	}

	queryOpts := structs.QueryOptions{
		Token: aclToken,
	}

	fooMeta := acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"}
	barMeta := acl.EnterpriseMeta{Partition: "ap1", Namespace: "bar"}
	bazMeta := acl.EnterpriseMeta{Partition: "ap2", Namespace: "baz"}

	fooDB := structs.NewServiceName("db", &fooMeta)
	barDB := structs.NewServiceName("db", &barMeta)

	fooDBIxnMatch := structs.SimplifiedIntentions{
		{
			ID:              "abc-123",
			SourceNS:        "default",
			SourceName:      "api",
			DestinationNS:   "foo",
			DestinationName: "db",
			Action:          structs.IntentionActionAllow,
		},
	}

	barDBIxnMatch := structs.SimplifiedIntentions{
		{
			ID:              "abc-123",
			SourceNS:        "default",
			SourceName:      "api",
			DestinationNS:   "bar",
			DestinationName: "db",
			Action:          structs.IntentionActionAllow,
		},
	}

	fooDBConfig := &structs.ServiceConfigResponse{
		ProxyConfig: map[string]interface{}{
			"protocol": "grpc",
		},
	}

	barDBConfig := &structs.ServiceConfigResponse{
		ProxyConfig: map[string]interface{}{
			"protocol": "http2",
		},
	}

	fooDBResolver := &structs.ConfigEntryResponse{
		Entry: &structs.ServiceResolverConfigEntry{
			Name:           "db",
			Kind:           structs.ServiceResolver,
			EnterpriseMeta: fooMeta,
			Redirect: &structs.ServiceResolverRedirect{
				Service:    "db",
				Datacenter: "dc2",
			},
		},
	}
	barDBResolver := &structs.ConfigEntryResponse{
		Entry: &structs.ServiceResolverConfigEntry{
			Name:           "db",
			Kind:           structs.ServiceResolver,
			EnterpriseMeta: fooMeta,
			Redirect: &structs.ServiceResolverRedirect{
				Service:    "db",
				Datacenter: "dc2",
			},
		},
	}

	type verificationStage struct {
		requiredWatches map[string]verifyWatchRequest
		events          []UpdateEvent
		verifySnapshot  func(t testing.TB, snap *ConfigSnapshot)
	}

	type testCase struct {
		// the state to operate on. the logger, source, cache,
		// ctx and cancel fields will be filled in by the test
		ns       structs.NodeService
		sourceDC string
		stages   []verificationStage
	}

	cases := map[string]testCase{
		"terminating-gateway-handle-update": {
			ns: structs.NodeService{
				Kind:           structs.ServiceKindTerminatingGateway,
				ID:             "terminating-gateway",
				Service:        "terminating-gateway",
				Address:        "10.0.1.1",
				EnterpriseMeta: barMeta,
			},
			sourceDC: "dc1",
			stages: []verificationStage{
				{
					requiredWatches: map[string]verifyWatchRequest{
						meshConfigEntryID:      genVerifyMeshConfigWatch("dc1"),
						rootsWatchID:           genVerifyDCSpecificWatch("dc1"),
						gatewayServicesWatchID: genVerifyGatewayServiceWatch("terminating-gateway", "dc1"),
					},
					events: []UpdateEvent{
						rootWatchEvent(),
						{
							CorrelationID: meshConfigEntryID,
							Result:        &structs.ConfigEntryResponse{},
						},
						{
							CorrelationID: gatewayServicesWatchID,
							Result: &structs.IndexedGatewayServices{
								Services: structs.GatewayServices{
									{
										Service: fooDB,
										Gateway: structs.NewServiceName("terminating-gateway", &barMeta),
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.TerminatingGateway.ValidServices(), 0)

						require.Len(t, snap.TerminatingGateway.WatchedServices, 1)
						require.Contains(t, snap.TerminatingGateway.WatchedServices, fooDB)
					},
				},
				{
					events: []UpdateEvent{
						{
							CorrelationID: gatewayServicesWatchID,
							Result: &structs.IndexedGatewayServices{
								Services: structs.GatewayServices{
									{
										Service: fooDB,
										Gateway: structs.NewServiceName("terminating-gateway", &barMeta),
									},
									{
										Service: barDB,
										Gateway: structs.NewServiceName("terminating-gateway", &barMeta),
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.TerminatingGateway.ValidServices(), 0)

						require.Len(t, snap.TerminatingGateway.WatchedServices, 2)
						require.Contains(t, snap.TerminatingGateway.WatchedServices, barDB)
						require.Contains(t, snap.TerminatingGateway.WatchedServices, fooDB)

						require.Len(t, snap.TerminatingGateway.WatchedIntentions, 2)
						require.Contains(t, snap.TerminatingGateway.WatchedIntentions, barDB)
						require.Contains(t, snap.TerminatingGateway.WatchedIntentions, fooDB)

						require.Len(t, snap.TerminatingGateway.WatchedLeaves, 2)
						require.Contains(t, snap.TerminatingGateway.WatchedLeaves, barDB)
						require.Contains(t, snap.TerminatingGateway.WatchedLeaves, fooDB)

						require.Len(t, snap.TerminatingGateway.WatchedConfigs, 2)
						require.Contains(t, snap.TerminatingGateway.WatchedConfigs, barDB)
						require.Contains(t, snap.TerminatingGateway.WatchedConfigs, fooDB)

						require.Len(t, snap.TerminatingGateway.WatchedResolvers, 2)
						require.Contains(t, snap.TerminatingGateway.WatchedResolvers, barDB)
						require.Contains(t, snap.TerminatingGateway.WatchedResolvers, fooDB)

						require.Len(t, snap.TerminatingGateway.GatewayServices, 2)
						require.Contains(t, snap.TerminatingGateway.GatewayServices, barDB)
						require.Contains(t, snap.TerminatingGateway.GatewayServices, fooDB)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						"external-service:ap1/foo/db": genVerifyServiceSpecificRequest_Enterprise("db", "", "dc1", fooMeta, false),
						"external-service:ap1/bar/db": genVerifyServiceSpecificRequest_Enterprise("db", "", "dc1", barMeta, false),
					},
					events: []UpdateEvent{
						{
							CorrelationID: "external-service:ap1/foo/db",
							Result: &structs.IndexedCheckServiceNodes{
								Nodes: structs.CheckServiceNodes{
									{
										Node: &structs.Node{
											Node:    "node1",
											Address: "127.0.0.1",
										},
										Service: &structs.NodeService{
											ID:             "db",
											Service:        "db",
											EnterpriseMeta: fooMeta,
										},
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.TerminatingGateway.ValidServices(), 0)

						require.Len(t, snap.TerminatingGateway.ServiceGroups, 1)
						require.Equal(t, snap.TerminatingGateway.ServiceGroups[fooDB],
							structs.CheckServiceNodes{
								{
									Node: &structs.Node{
										Node:    "node1",
										Address: "127.0.0.1",
									},
									Service: &structs.NodeService{
										ID:             "db",
										Service:        "db",
										EnterpriseMeta: fooMeta,
									},
								},
							},
						)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						serviceIntentionsIDPrefix + "ap1/foo/db": genVerifyIntentionWatch_Enterprise("db", "foo", "dc1", "ap1"),
						serviceIntentionsIDPrefix + "ap1/bar/db": genVerifyIntentionWatch_Enterprise("db", "bar", "dc1", "ap1"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: serviceIntentionsIDPrefix + "ap1/foo/db",
							Result:        fooDBIxnMatch,
							Err:           nil,
						},
						{
							CorrelationID: serviceIntentionsIDPrefix + "ap1/bar/db",
							Result:        barDBIxnMatch,
							Err:           nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.TerminatingGateway.ValidServices(), 0)

						require.Len(t, snap.TerminatingGateway.Intentions, 2)
						{
							dbIxn, ok := snap.TerminatingGateway.Intentions[fooDB]
							require.True(t, ok)
							require.Equal(t, fooDBIxnMatch, dbIxn)
						}
						{
							dbIxn, ok := snap.TerminatingGateway.Intentions[barDB]
							require.True(t, ok)
							require.Equal(t, barDBIxnMatch, dbIxn)
						}
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						"service-leaf:ap1/foo/db": genVerifyLeafWatch_Enterprise("db", "foo", "dc1"),
						"service-leaf:ap1/bar/db": genVerifyLeafWatch_Enterprise("db", "bar", "dc1"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: "service-leaf:ap1/foo/db",
							Result:        issuedCert,
							Err:           nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.TerminatingGateway.ValidServices(), 0)

						require.Len(t, snap.TerminatingGateway.ServiceLeaves, 1)
						require.Equal(t, snap.TerminatingGateway.ServiceLeaves[fooDB], issuedCert)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						serviceConfigIDPrefix + "ap1/foo/db": genVerifyResolvedConfigWatch_Enterprise("db", "foo", "dc1"),
						serviceConfigIDPrefix + "ap1/bar/db": genVerifyResolvedConfigWatch_Enterprise("db", "bar", "dc1"),
					},
					events: []UpdateEvent{
						{
							CorrelationID: serviceConfigIDPrefix + "ap1/foo/db",
							Result:        fooDBConfig,
							Err:           nil,
						},
						{
							CorrelationID: serviceConfigIDPrefix + "ap1/bar/db",
							Result:        barDBConfig,
							Err:           nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.TerminatingGateway.ValidServices(), 0)

						require.Len(t, snap.TerminatingGateway.ServiceConfigs, 2)
						require.Equal(t, snap.TerminatingGateway.ServiceConfigs[fooDB], fooDBConfig)
						require.Equal(t, snap.TerminatingGateway.ServiceConfigs[barDB], barDBConfig)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						serviceResolverIDPrefix + "ap1/foo/db": genVerifyResolverWatch_Enterprise("db", "foo", "dc1", structs.ServiceResolver),
						serviceResolverIDPrefix + "ap1/bar/db": genVerifyResolverWatch_Enterprise("db", "bar", "dc1", structs.ServiceResolver),
					},
					events: []UpdateEvent{
						{
							CorrelationID: serviceResolverIDPrefix + "ap1/foo/db",
							Result:        fooDBResolver,
							Err:           nil,
						},
						{
							CorrelationID: serviceResolverIDPrefix + "ap1/bar/db",
							Result:        barDBResolver,
							Err:           nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						// Finally we have everything we need for foo/db
						require.Equal(t, []structs.ServiceName{fooDB}, snap.TerminatingGateway.ValidServices())

						require.Len(t, snap.TerminatingGateway.ServiceResolversSet, 2)
						require.True(t, snap.TerminatingGateway.ServiceResolversSet[fooDB])
						require.True(t, snap.TerminatingGateway.ServiceResolversSet[barDB])

						require.Len(t, snap.TerminatingGateway.ServiceResolvers, 2)
						require.Equal(t, fooDBResolver.Entry, snap.TerminatingGateway.ServiceResolvers[fooDB])
						require.Equal(t, barDBResolver.Entry, snap.TerminatingGateway.ServiceResolvers[barDB])
					},
				},
				{
					events: []UpdateEvent{
						{
							CorrelationID: gatewayServicesWatchID,
							Result: &structs.IndexedGatewayServices{
								Services: structs.GatewayServices{
									{
										Service: barDB,
										Gateway: structs.NewServiceName("terminating-gateway", &barMeta),
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.TerminatingGateway.ValidServices(), 0)

						// All the watches should have been cancelled for db in foo namespace
						require.Len(t, snap.TerminatingGateway.WatchedServices, 1)
						require.Contains(t, snap.TerminatingGateway.WatchedServices, barDB)

						require.Len(t, snap.TerminatingGateway.WatchedIntentions, 1)
						require.Contains(t, snap.TerminatingGateway.WatchedIntentions, barDB)

						require.Len(t, snap.TerminatingGateway.WatchedLeaves, 1)
						require.Contains(t, snap.TerminatingGateway.WatchedLeaves, barDB)

						require.Len(t, snap.TerminatingGateway.WatchedConfigs, 1)
						require.Contains(t, snap.TerminatingGateway.WatchedConfigs, barDB)

						require.Len(t, snap.TerminatingGateway.WatchedResolvers, 1)
						require.Contains(t, snap.TerminatingGateway.WatchedResolvers, barDB)

						require.Len(t, snap.TerminatingGateway.ServiceResolvers, 1)
						require.Equal(t, barDBResolver.Entry, snap.TerminatingGateway.ServiceResolvers[barDB])

						require.Len(t, snap.TerminatingGateway.GatewayServices, 1)
						require.Contains(t, snap.TerminatingGateway.GatewayServices, barDB)

						// There was no update event for bar DB's leaf/endpoints, so length is 0
						require.Len(t, snap.TerminatingGateway.ServiceGroups, 0)
						require.Len(t, snap.TerminatingGateway.ServiceLeaves, 0)
					},
				},
			},
		},
		"ingress-gateway-handle-update": {
			ns: structs.NodeService{
				Kind:           structs.ServiceKindIngressGateway,
				ID:             "ingress-gateway",
				Service:        "ingress-gateway",
				Address:        "10.0.1.1",
				EnterpriseMeta: fooMeta,
			},
			sourceDC: "dc1",
			stages: []verificationStage{
				{
					requiredWatches: map[string]verifyWatchRequest{
						meshConfigEntryID:      genVerifyMeshConfigWatch("dc1"),
						gatewayConfigWatchID:   genVerifyConfigEntryWatch_Enterprise(structs.IngressGateway, "ingress-gateway", "foo", "dc1"),
						rootsWatchID:           genVerifyDCSpecificWatch("dc1"),
						gatewayServicesWatchID: genVerifyGatewayServiceWatch("ingress-gateway", "dc1"),
					},
					events: []UpdateEvent{
						rootWatchEvent(),
						{
							CorrelationID: meshConfigEntryID,
							Result:        &structs.ConfigEntryResponse{},
						},
						ingressConfigWatchEvent(true, false),
						{
							CorrelationID: gatewayServicesWatchID,
							Result: &structs.IndexedGatewayServices{
								Services: structs.GatewayServices{
									{
										Service:  structs.NewServiceName("db", &bazMeta),
										Gateway:  structs.NewServiceName("ingress-gateway", &fooMeta),
										Port:     8080,
										Protocol: "tcp",
									},
								},
							},
							Err: nil,
						},
						{
							CorrelationID: leafWatchID,
							Result:        issuedCert,
							Err:           nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.IngressGateway.Upstreams, 1)
						listenerKey := IngressListenerKey{Port: 8080, Protocol: "tcp"}
						upstreams := snap.IngressGateway.Upstreams[listenerKey]
						require.Len(t, upstreams, 1)
						require.Equal(t, upstreams[0].DestinationName, "db")
						require.Equal(t, upstreams[0].DestinationNamespace, bazMeta.Namespace)
						require.Equal(t, upstreams[0].DestinationPartition, bazMeta.Partition)
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						leafWatchID: genVerifyLeafWatchWithDNSSANs_Enterprise(
							"ingress-gateway", "foo", "dc1",
							[]string{
								"*.ingress.baz.consul.",
								"*.ingress.baz.dc1.consul.",
								"*.ingress.baz.alt.consul.",
								"*.ingress.baz.dc1.alt.consul.",
							},
						),
					},
					events: []UpdateEvent{
						{
							CorrelationID: gatewayServicesWatchID,
							Result: &structs.IndexedGatewayServices{
								Services: structs.GatewayServices{
									{
										Service:  structs.NewServiceName("db", &bazMeta),
										Gateway:  structs.NewServiceName("ingress-gateway", &barMeta),
										Port:     8080,
										Protocol: "tcp",
									},
									{
										Service:  structs.NewServiceName("db", &barMeta),
										Gateway:  structs.NewServiceName("ingress-gateway", &barMeta),
										Port:     8080,
										Protocol: "tcp",
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						listenerKey := IngressListenerKey{Port: 8080, Protocol: "tcp"}
						upstreams := snap.IngressGateway.Upstreams[listenerKey]
						require.Len(t, upstreams, 2)

						require.True(t, snap.Valid(), "gateway with service list is valid")
						require.Len(t, snap.IngressGateway.WatchedDiscoveryChains, 2)
						for _, u := range upstreams {
							require.Contains(t, snap.IngressGateway.WatchedDiscoveryChains, NewUpstreamID(&u))
						}
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						"discovery-chain:ap2/baz/db": genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
							Name:                 "db",
							EvaluateInDatacenter: "dc1",
							EvaluateInNamespace:  "baz",
							EvaluateInPartition:  "ap2",
							Datacenter:           "dc1",
							QueryOptions:         queryOpts,
						}),
						"discovery-chain:ap1/bar/db": genVerifyDiscoveryChainWatch(&structs.DiscoveryChainRequest{
							Name:                 "db",
							EvaluateInDatacenter: "dc1",
							EvaluateInNamespace:  "bar",
							EvaluateInPartition:  "ap1",
							Datacenter:           "dc1",
							QueryOptions:         queryOpts,
						}),
						leafWatchID: genVerifyLeafWatchWithDNSSANs_Enterprise(
							"ingress-gateway", "foo", "dc1",
							[]string{
								"*.ingress.baz.consul.",
								"*.ingress.baz.dc1.consul.",
								"*.ingress.baz.alt.consul.",
								"*.ingress.baz.dc1.alt.consul.",
								"*.ingress.bar.consul.",
								"*.ingress.bar.dc1.consul.",
								"*.ingress.bar.alt.consul.",
								"*.ingress.bar.dc1.alt.consul.",
							},
						),
					},
					events: []UpdateEvent{
						{
							CorrelationID: "discovery-chain:ap2/baz/db",
							Result: &structs.DiscoveryChainResponse{
								Chain: discoverychain.TestCompileConfigEntries(t, "db", "baz", "ap2", "dc1", "trustdomain.consul", nil, nil),
							},
							Err: nil,
						},
						{
							CorrelationID: "discovery-chain:ap1/bar/db",
							Result: &structs.DiscoveryChainResponse{
								Chain: discoverychain.TestCompileConfigEntries(t, "db", "bar", "ap1", "dc1", "trustdomain.consul", nil, nil),
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.Len(t, snap.IngressGateway.WatchedUpstreams, 2)
						require.Contains(t, snap.IngressGateway.WatchedUpstreams, UID("ap2/baz/db"))
						require.Contains(t, snap.IngressGateway.WatchedUpstreams, UID("ap1/bar/db"))
					},
				},
				{
					requiredWatches: map[string]verifyWatchRequest{
						"upstream-target:db.baz.ap2.dc1:ap2/baz/db": genVerifyServiceSpecificRequest_Enterprise("db", "", "dc1", bazMeta, true),
						"upstream-target:db.bar.ap1.dc1:ap1/bar/db": genVerifyServiceSpecificRequest_Enterprise("db", "", "dc1", barMeta, true),
					},
					events: []UpdateEvent{
						{
							CorrelationID: "upstream-target:db.baz.ap2.dc1:ap2/baz/db",
							Result: &structs.IndexedCheckServiceNodes{
								Nodes: structs.CheckServiceNodes{
									{
										Node: &structs.Node{
											Node:    "node1",
											Address: "127.0.0.1",
										},
										Service: &structs.NodeService{
											ID:             "db",
											Service:        "db",
											EnterpriseMeta: bazMeta,
										},
									},
								},
							},
							Err: nil,
						},
						{
							CorrelationID: "upstream-target:db.bar.ap1.dc1:ap1/bar/db",
							Result: &structs.IndexedCheckServiceNodes{
								Nodes: structs.CheckServiceNodes{
									{
										Node: &structs.Node{
											Node:    "node1",
											Address: "127.0.0.1",
										},
										Service: &structs.NodeService{
											ID:             "db",
											Service:        "db",
											EnterpriseMeta: barMeta,
										},
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						require.Len(t, snap.IngressGateway.WatchedUpstreamEndpoints, 2)
						require.Contains(t, snap.IngressGateway.WatchedUpstreamEndpoints, UID("ap2/baz/db"))
						require.Contains(t, snap.IngressGateway.WatchedUpstreamEndpoints, UID("ap1/bar/db"))
						require.Contains(t, snap.IngressGateway.WatchedUpstreamEndpoints[UID("ap2/baz/db")], "db.baz.ap2.dc1")
						require.Contains(t, snap.IngressGateway.WatchedUpstreamEndpoints[UID("ap1/bar/db")], "db.bar.ap1.dc1")
						require.Equal(t, snap.IngressGateway.WatchedUpstreamEndpoints[UID("ap2/baz/db")]["db.baz.ap2.dc1"],
							structs.CheckServiceNodes{
								{
									Node: &structs.Node{
										Node:    "node1",
										Address: "127.0.0.1",
									},
									Service: &structs.NodeService{
										ID:             "db",
										Service:        "db",
										EnterpriseMeta: bazMeta,
									},
								},
							},
						)
						require.Equal(t, snap.IngressGateway.WatchedUpstreamEndpoints[UID("ap1/bar/db")]["db.bar.ap1.dc1"],
							structs.CheckServiceNodes{
								{
									Node: &structs.Node{
										Node:    "node1",
										Address: "127.0.0.1",
									},
									Service: &structs.NodeService{
										ID:             "db",
										Service:        "db",
										EnterpriseMeta: barMeta,
									},
								},
							},
						)
					},
				},
				{
					events: []UpdateEvent{
						{
							CorrelationID: gatewayServicesWatchID,
							Result: &structs.IndexedGatewayServices{
								Services: structs.GatewayServices{
									{
										Service:  structs.NewServiceName("db", &barMeta),
										Gateway:  structs.NewServiceName("ingress-gateway", &fooMeta),
										Port:     8080,
										Protocol: "tcp",
									},
								},
							},
							Err: nil,
						},
					},
					verifySnapshot: func(t testing.TB, snap *ConfigSnapshot) {
						listenerKey := IngressListenerKey{Port: 8080, Protocol: "tcp"}
						upstreams := snap.IngressGateway.Upstreams[listenerKey]
						require.Len(t, upstreams, 1)
						require.Equal(t, upstreams[0].DestinationName, "db")
						require.Equal(t, upstreams[0].DestinationNamespace, barMeta.Namespace)
						require.Equal(t, upstreams[0].DestinationPartition, barMeta.Partition)
					},
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			proxyID := ProxyID{ServiceID: tc.ns.CompoundServiceID()}

			sc := stateConfig{
				logger: testutil.Logger(t),
				source: &structs.QuerySource{
					Datacenter: tc.sourceDC,
				},
				dnsConfig: DNSConfig{
					Domain:    "consul.",
					AltDomain: "alt.consul.",
				},
			}
			wr := recordWatches(&sc)

			state, err := newState(proxyID, &tc.ns, testSource, "", sc, rate.NewLimiter(rate.Inf, 0))

			// verify building the initial state worked
			require.NoError(t, err)
			require.NotNil(t, state)

			// setup the ctx as initWatches expects this to be there
			var ctx context.Context
			ctx, state.cancel = context.WithCancel(context.Background())

			snap, err := state.handler.initialize(ctx)
			require.NoError(t, err)

			//--------------------------------------------------------------------
			//
			// All the nested subtests here are to make failures easier to
			// correlate back with the test table
			//
			//--------------------------------------------------------------------

			for idx, stage := range tc.stages {
				require.True(t, t.Run(fmt.Sprintf("stage-%d", idx), func(t *testing.T) {
					for correlationId, verifier := range stage.requiredWatches {
						require.True(t, t.Run(correlationId, func(t *testing.T) {
							wr.verify(t, correlationId, verifier)
						}))
					}

					// the state is not currently executing the run method in a goroutine
					// therefore we just tell it about the updates
					for eveIdx, event := range stage.events {
						require.True(t, t.Run(fmt.Sprintf("update-%d", eveIdx), func(t *testing.T) {
							require.NoError(t, state.handler.handleUpdate(ctx, event, &snap))
						}))
					}

					// verify the snapshot
					if stage.verifySnapshot != nil {
						stage.verifySnapshot(t, &snap)
					}
				}))
			}
		})
	}
}

func Test_hostnameEndpoints_Partitions(t *testing.T) {
	type testCase struct {
		name     string
		localKey GatewayKey
		nodes    structs.CheckServiceNodes
		want     structs.CheckServiceNodes
	}
	run := func(t *testing.T, tc testCase) {
		logger := hclog.New(nil)
		got := hostnameEndpoints(logger, tc.localKey, tc.nodes)
		require.Equal(t, tc.want, got)
	}

	cases := []testCase{
		{
			name:     "same locality and no LAN hostname endpoints",
			localKey: GatewayKey{Datacenter: "dc1", Partition: "west"},
			nodes: structs.CheckServiceNodes{
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"10.0.1.1", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-1.elb.notaws.com", Port: 443}),
				},
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"10.0.2.2", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-2.elb.notaws.com", Port: 443}),
				},
			},
			want: nil,
		},
		{
			name:     "same locality and one LAN hostname endpoint",
			localKey: GatewayKey{Datacenter: "dc1", Partition: "west"},
			nodes: structs.CheckServiceNodes{
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"gateway.mydomain", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-1.elb.notaws.com", Port: 443}),
				},
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"10.0.2.2", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-2.elb.notaws.com", Port: 443}),
				},
			},
			want: structs.CheckServiceNodes{
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"gateway.mydomain", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-1.elb.notaws.com", Port: 443}),
				},
			},
		},
		{
			name:     "different dc and one WAN hostname endpoint",
			localKey: GatewayKey{Datacenter: "dc2", Partition: acl.DefaultPartitionName},
			nodes: structs.CheckServiceNodes{
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"gateway.mydomain", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "8.8.8.8", Port: 443}),
				},
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"10.0.2.2", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-2.elb.notaws.com", Port: 443}),
				},
			},
			want: structs.CheckServiceNodes{
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"10.0.2.2", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-2.elb.notaws.com", Port: 443}),
				},
			},
		},
		{
			name:     "different partition and one WAN hostname endpoint",
			localKey: GatewayKey{Datacenter: "dc2", Partition: acl.DefaultPartitionName},
			nodes: structs.CheckServiceNodes{
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"gateway.mydomain", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "8.8.8.8", Port: 443}),
				},
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"10.0.2.2", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-2.elb.notaws.com", Port: 443}),
				},
			},
			want: structs.CheckServiceNodes{
				{
					Node: &structs.Node{
						Node:       "mesh-gateway",
						Datacenter: "dc1",
						Partition:  "west",
					},
					Service: structs.TestNodeServiceMeshGatewayWithAddrs(t,
						"10.0.2.2", 8443,
						structs.ServiceAddress{},
						structs.ServiceAddress{Address: "123.us-west-2.elb.notaws.com", Port: 443}),
				},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run(t, c)
		})
	}
}
