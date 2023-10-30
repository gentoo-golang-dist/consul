//go:build consulent

package xds

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	envoy_endpoint_v3 "github.com/envoyproxy/go-control-plane/envoy/config/endpoint/v3"
	"github.com/mitchellh/copystructure"
	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/xds/response"
	"github.com/hashicorp/consul/agent/xds/testcommon"

	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/go-hclog"
)

func Test_endpointsFromSnapshot_Enterprise(t *testing.T) {
	// TODO: we should move all of these to getEnterpriseGoldenTestCases
	// eventually to test all of the xDS types at once with the same input,
	// just as it would be triggered by our xDS server.
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	tests := []endpointTestCase{
		{
			// this test ensures that the cluster names for local services
			// get created with the namespaces instead of "default"
			name:   "mesh-gateway-namespaced",
			create: proxycfg.TestConfigSnapshotMeshGateway_Namespaces,
		},
		{
			// this test ensures that the partition is encoded for gateways
			// in the non-default partition.
			name:   "mesh-gateway-partitioned",
			create: proxycfg.TestConfigSnapshotMeshGateway_Partitions,
		},
		{
			// this test ensures that the cluster names
			// get created with the given namespaces instead of "default"
			name:   "proxy-namespaced",
			create: proxycfg.TestConfigSnapshot_Enterprise,
		},
		{
			// this test ensures that clusters are created with
			// endpoints for partitioned gateways
			name: "proxy-cross-partition-mgw",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, true, nil, nil)
			},
		},
		{
			// this test ensures that clusters are created using WAN
			// address of the upstream's endpoints
			name: "proxy-cross-partition-without-mgw",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, nil, nil)
			},
		},
		{
			name:   "ingress-partitioned",
			create: proxycfg.TestConfigSnapshotIngress_Enterprise,
		},
	}

	type entOnlyCase struct {
		name      string
		variation string
		nsFn      func(ns *structs.NodeService)
	}
	tcs := []entOnlyCase{
		{
			name:      "connect-proxy-with-chain-and-order-by-locality-failover",
			variation: "order-by-locality-failover",
		},
		{
			name:      "connect-proxy-failover-to-sameness-group",
			variation: "failover-to-sameness-group",
		},
		{
			name:      "connect-proxy-default-for-failover-sameness-group",
			variation: "failover-to-default-for-failover-sameness-group",
		},
		{
			name:      "connect-proxy-redirect-to-sameness-group",
			variation: "redirect-to-sameness-group",
		},
		{
			name:      "locality-aware-routing",
			variation: "locality-aware-routing",
			nsFn: func(ns *structs.NodeService) {
				ns.Locality = &structs.Locality{Region: "us-west-1", Zone: "us-west-1b"}
			},
		},
	}

	for _, c := range tcs {
		variation := c.variation
		tests = append(tests,
			endpointTestCase{
				name: c.name,
				create: func(t testinf.T) *proxycfg.ConfigSnapshot {
					return proxycfg.TestConfigSnapshotDiscoveryChain(t, variation, false, c.nsFn, nil)
				},
			},
			endpointTestCase{
				name: fmt.Sprintf("%s-non-default-ap-ns", c.name),
				create: func(t testinf.T) *proxycfg.ConfigSnapshot {
					return proxycfg.TestConfigSnapshotDiscoveryChain(t, variation, true, c.nsFn, nil)
				},
			})
	}

	tests = append(tests, makeEndpointDiscoChainTests(true)...)

	latestEnvoyVersion := xdscommon.EnvoyVersions[0]
	for _, envoyVersion := range xdscommon.EnvoyVersions {
		sf, err := xdscommon.DetermineSupportedProxyFeaturesFromString(envoyVersion)
		require.NoError(t, err)
		t.Run("envoy-"+envoyVersion, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					// Sanity check default with no overrides first
					snap := tt.create(t)

					// We need to replace the TLS certs with deterministic ones to make golden
					// files workable. Note we don't update these otherwise they'd change
					// golden files for every test case and so not be any use!
					testcommon.SetupTLSRootsAndLeaf(t, snap)

					// Need server just for logger dependency
					g := NewResourceGenerator(testutil.Logger(t), nil, false)
					g.ProxyFeatures = sf

					endpoints, err := g.endpointsFromSnapshot(snap)
					require.NoError(t, err)

					sort.Slice(endpoints, func(i, j int) bool {
						return endpoints[i].(*envoy_endpoint_v3.ClusterLoadAssignment).ClusterName < endpoints[j].(*envoy_endpoint_v3.ClusterLoadAssignment).ClusterName
					})
					r, err := response.CreateResponse(xdscommon.EndpointType, "00000001", "00000001", endpoints)
					require.NoError(t, err)

					t.Run("current", func(t *testing.T) {
						gotJSON := protoToJSON(t, r)

						gName := "enterprise-" + tt.name
						if tt.overrideGoldenName != "" {
							gName = tt.overrideGoldenName
						}

						require.JSONEq(t, goldenEnvoy(t, filepath.Join("endpoints", gName), envoyVersion, latestEnvoyVersion, gotJSON), gotJSON)
					})
				})
			}
		})
	}
}

func Test_makeLoadAssignment_Enterprise(t *testing.T) {
	csn1 := structs.CheckServiceNode{
		Node: &structs.Node{
			ID:         "node1-id",
			Node:       "node1",
			Address:    "10.10.10.10",
			Datacenter: "dc1",
			Locality: &structs.Locality{
				Region: "us-west-2",
				Zone:   "us-west-2b",
			},
		},
		Service: &structs.NodeService{
			Service: "web",
			Port:    1234,
			Locality: &structs.Locality{
				Region: "us-west-2",
				Zone:   "us-west-2a",
			},
		},
		Checks: structs.HealthChecks{
			&structs.HealthCheck{
				Node:    "node1",
				CheckID: "serfHealth",
				Status:  "passing",
			},
			&structs.HealthCheck{
				Node:      "node1",
				ServiceID: "web",
				CheckID:   "web:check",
				Status:    "passing",
			},
		},
	}
	csn2 := structs.CheckServiceNode{
		Node: &structs.Node{
			ID:         "node2-id",
			Node:       "node2",
			Address:    "10.10.10.20",
			Datacenter: "dc1",
		},
		Service: &structs.NodeService{
			Service: "web",
			Port:    1234,
			Locality: &structs.Locality{
				Region: "us-west-1",
				Zone:   "us-west-1b",
			},
		},
		Checks: structs.HealthChecks{
			&structs.HealthCheck{
				Node:    "node2",
				CheckID: "serfHealth",
				Status:  "passing",
			},
			&structs.HealthCheck{
				Node:      "node2",
				ServiceID: "web",
				CheckID:   "web:check",
				Status:    "passing",
			},
		},
	}
	csn3 := structs.CheckServiceNode{
		Node: &structs.Node{
			ID:         "node3-id",
			Node:       "node3",
			Address:    "10.10.10.30",
			Datacenter: "dc1",
		},
		Service: &structs.NodeService{
			Service: "web",
			Port:    1234,
			Locality: &structs.Locality{
				Region: "us-west-1",
				Zone:   "us-west-1a",
			},
		},
		Checks: structs.HealthChecks{
			&structs.HealthCheck{
				Node:    "node3",
				CheckID: "serfHealth",
				Status:  "passing",
			},
			&structs.HealthCheck{
				Node:      "node3",
				ServiceID: "web",
				CheckID:   "web:check",
				Status:    "passing",
			},
		},
	}
	csn4 := structs.CheckServiceNode{
		Node: &structs.Node{
			ID:         "node4-id",
			Node:       "node4",
			Address:    "10.10.10.40",
			Datacenter: "dc1",
		},
		Service: &structs.NodeService{
			Service: "web",
			Port:    1234,
			Locality: &structs.Locality{
				Region: "us-west-1",
				Zone:   "us-west-1b",
			},
		},
		Checks: structs.HealthChecks{
			&structs.HealthCheck{
				Node:    "node4",
				CheckID: "serfHealth",
				Status:  "passing",
			},
			&structs.HealthCheck{
				Node:      "node4",
				ServiceID: "web",
				CheckID:   "web:check",
				Status:    "passing",
			},
		},
	}
	testCheckServiceNodes := structs.CheckServiceNodes{
		csn1,
		csn2,
		csn3,
		csn4,
	}

	testWeightedCheckServiceNodesRaw, err := copystructure.Copy(testCheckServiceNodes)
	require.NoError(t, err)
	testWeightedCheckServiceNodes := testWeightedCheckServiceNodesRaw.(structs.CheckServiceNodes)

	testWeightedCheckServiceNodes[0].Service.Weights = &structs.Weights{
		Passing: 10,
		Warning: 1,
	}
	testWeightedCheckServiceNodes[1].Service.Weights = &structs.Weights{
		Passing: 5,
		Warning: 0,
	}
	testWeightedCheckServiceNodes[2].Service.Weights = &structs.Weights{
		Passing: 3,
		Warning: 0,
	}
	testWeightedCheckServiceNodes[3].Service.Weights = &structs.Weights{
		Passing: 4,
		Warning: 0,
	}
	testWarningCheckServiceNodesRaw, err := copystructure.Copy(testWeightedCheckServiceNodes)
	require.NoError(t, err)
	testWarningCheckServiceNodes := testWarningCheckServiceNodesRaw.(structs.CheckServiceNodes)

	testWarningCheckServiceNodes[0].Checks[0].Status = "warning"
	testWarningCheckServiceNodes[1].Checks[0].Status = "warning"
	testWarningCheckServiceNodes[2].Checks[0].Status = "warning"
	testWarningCheckServiceNodes[3].Checks[0].Status = "warning"

	// TODO(rb): test onlypassing
	tests := []struct {
		name             string
		clusterName      string
		locality         *structs.Locality
		endpoints        []loadAssignmentEndpointGroup
		wantNoneMode     *envoy_endpoint_v3.ClusterLoadAssignment
		wantFailoverMode *envoy_endpoint_v3.ClusterLoadAssignment
	}{
		{
			name:        "no instances",
			clusterName: "service:test",
			endpoints: []loadAssignmentEndpointGroup{
				{Endpoints: nil},
			},
			wantNoneMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{{
					LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{},
				}},
			},
			wantFailoverMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints:   []*envoy_endpoint_v3.LocalityLbEndpoints{},
			},
		},
		{
			name:        "instances, no weights",
			clusterName: "service:test",
			endpoints: []loadAssignmentEndpointGroup{
				{Endpoints: testCheckServiceNodes},
			},
			wantNoneMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{{
					LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.10", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.20", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.30", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.40", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
					},
				}},
			},
			wantFailoverMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{
					{
						Priority: 0,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.30", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 1,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.20", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.40", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 2,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.10", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
				},
				Policy: &envoy_endpoint_v3.ClusterLoadAssignment_Policy{
					OverprovisioningFactor: &wrapperspb.UInt32Value{
						Value: 100000,
					}},
			},
		},
		{
			name:        "instances, healthy weights",
			clusterName: "service:test",
			endpoints: []loadAssignmentEndpointGroup{
				{Endpoints: testWeightedCheckServiceNodes},
			},
			wantNoneMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{{
					LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.10", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(10),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.20", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(5),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.30", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(3),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.40", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(4),
						},
					},
				}},
			},
			wantFailoverMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{
					{
						Priority: 0,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.30", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(3),
							},
						},
					},
					{
						Priority: 1,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.20", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(5),
							},
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.40", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(4),
							},
						},
					},
					{
						Priority: 2,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.10", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(10),
							},
						},
					},
				},
				Policy: &envoy_endpoint_v3.ClusterLoadAssignment_Policy{
					OverprovisioningFactor: &wrapperspb.UInt32Value{
						Value: 100000,
					}},
			},
		},
		{
			name:        "instances, warning weights",
			clusterName: "service:test",
			endpoints: []loadAssignmentEndpointGroup{
				{Endpoints: testWarningCheckServiceNodes},
			},
			wantNoneMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{{
					LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.10", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.20", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_UNHEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.30", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_UNHEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
						{
							HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
								Endpoint: &envoy_endpoint_v3.Endpoint{
									Address: response.MakeAddress("10.10.10.40", 1234),
								}},
							HealthStatus:        envoy_core_v3.HealthStatus_UNHEALTHY,
							LoadBalancingWeight: response.MakeUint32Value(1),
						},
					},
				}},
			},
			wantFailoverMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{
					{
						Priority: 0,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.30", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_UNHEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 1,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.20", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_UNHEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.40", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_UNHEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 2,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.10", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
				},
				Policy: &envoy_endpoint_v3.ClusterLoadAssignment_Policy{
					OverprovisioningFactor: &wrapperspb.UInt32Value{
						Value: 100000,
					}},
			},
		},
		{
			name:        "multiple load assignment groups",
			clusterName: "service:test",
			endpoints: []loadAssignmentEndpointGroup{
				{Endpoints: structs.CheckServiceNodes{csn1, csn3, csn4}},
				{Endpoints: structs.CheckServiceNodes{csn2}},
			},
			wantNoneMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Policy: &envoy_endpoint_v3.ClusterLoadAssignment_Policy{
					OverprovisioningFactor: response.MakeUint32Value(100000),
				},
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{
					{
						Priority: 0,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.10", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.30", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.40", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 1,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.20", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
				},
			},
			wantFailoverMode: &envoy_endpoint_v3.ClusterLoadAssignment{
				ClusterName: "service:test",
				Policy: &envoy_endpoint_v3.ClusterLoadAssignment_Policy{
					OverprovisioningFactor: response.MakeUint32Value(100000),
				},
				Endpoints: []*envoy_endpoint_v3.LocalityLbEndpoints{
					{
						Priority: 0,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.30", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 1,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.40", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 2,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.10", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
					{
						Priority: 3,
						LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{
							{
								HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
									Endpoint: &envoy_endpoint_v3.Endpoint{
										Address: response.MakeAddress("10.10.10.20", 1234),
									}},
								HealthStatus:        envoy_core_v3.HealthStatus_HEALTHY,
								LoadBalancingWeight: response.MakeUint32Value(1),
							},
						},
					},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run("none - "+tt.name, func(t *testing.T) {
			got := makeLoadAssignment(
				hclog.NewNullLogger(),
				&proxycfg.ConfigSnapshot{ServiceLocality: &structs.Locality{Region: "us-west-1", Zone: "us-west-1a"}},
				tt.clusterName,
				nil,
				tt.endpoints,
				proxycfg.GatewayKey{Datacenter: "dc1"},
			)
			require.Equal(t, tt.wantNoneMode, got)

		})

		t.Run("failover - "+tt.name, func(t *testing.T) {
			got := makeLoadAssignment(
				hclog.NewNullLogger(),
				&proxycfg.ConfigSnapshot{ServiceLocality: &structs.Locality{Region: "us-west-1", Zone: "us-west-1a"}},
				tt.clusterName,
				&structs.DiscoveryPrioritizeByLocality{Mode: "failover"},
				tt.endpoints,
				proxycfg.GatewayKey{Datacenter: "dc1"},
			)
			require.Equal(t, tt.wantFailoverMode, got)
		})
	}
}
