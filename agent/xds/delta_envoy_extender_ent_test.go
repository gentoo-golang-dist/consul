//go:build consulent

package xds

import (
	"path/filepath"
	"sort"
	"testing"

	envoy_cluster_v3 "github.com/envoyproxy/go-control-plane/envoy/config/cluster/v3"
	envoy_endpoint_v3 "github.com/envoyproxy/go-control-plane/envoy/config/endpoint/v3"
	envoy_listener_v3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	"github.com/hashicorp/go-hclog"
	goversion "github.com/hashicorp/go-version"
	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul/discoverychain"
	faultinjection "github.com/hashicorp/consul/agent/envoyextensions/enterprise/fault-injection"
	"github.com/hashicorp/consul/agent/envoyextensions/enterprise/localratelimiter"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/xds/extensionruntime"
	"github.com/hashicorp/consul/agent/xds/response"
	"github.com/hashicorp/consul/agent/xds/testcommon"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/version"
)

func TestEnvoyExtenderWithSnapshot(t *testing.T) {
	consulVersion, _ := goversion.NewVersion(version.Version)
	// If opposite is true, the returned service defaults config entry will have
	// payload-passthrough=true and invocation-mode=asynchronous.
	// Otherwise payload-passthrough=false and invocation-mode=synchronous.
	// This is used to test all the permutations.
	makeLambdaServiceDefaults := func(opposite bool) *structs.ServiceConfigEntry {
		payloadPassthrough := true
		if opposite {
			payloadPassthrough = false
		}

		invocationMode := "synchronous"
		if opposite {
			invocationMode = "asynchronous"
		}

		return &structs.ServiceConfigEntry{
			Kind:     structs.ServiceDefaults,
			Name:     "db",
			Protocol: "http",
			EnvoyExtensions: []structs.EnvoyExtension{
				{
					Name: api.BuiltinAWSLambdaExtension,
					Arguments: map[string]interface{}{
						"ARN":                "arn:aws:lambda:us-east-1:111111111111:function:lambda-1234",
						"PayloadPassthrough": payloadPassthrough,
						"InvocationMode":     invocationMode,
					},
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "zip",
				Namespace: "bar",
			},
		}
	}

	dbUID := proxycfg.NewUpstreamID(&structs.Upstream{
		DestinationName:      "db",
		DestinationNamespace: "bar",
		DestinationPartition: "zip",
		LocalBindPort:        9191,
	})
	db1Set := configentry.NewDiscoveryChainSet()
	db1Set.AddEntries(makeLambdaServiceDefaults(false))
	db2Set := configentry.NewDiscoveryChainSet()
	db2Set.AddEntries(makeLambdaServiceDefaults(true))
	dbChain1 := discoverychain.TestCompileConfigEntries(t, "db", "bar", "zip", "dc1", connect.TestClusterID+".consul", nil, db1Set)
	dbChain2 := discoverychain.TestCompileConfigEntries(t, "db", "bar", "zip", "dc1", connect.TestClusterID+".consul", nil, db2Set)
	upstreamNodes := proxycfg.TestUpstreamNodes_Enterprise(t, "zip")
	for _, node := range upstreamNodes {
		node.Service.Kind = structs.ServiceKindTerminatingGateway
	}

	tests := []struct {
		name   string
		create func(t testinf.T) *proxycfg.ConfigSnapshot
	}{
		{
			name: "lambda-connect-proxy",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, nil, []proxycfg.UpdateEvent{
					{
						CorrelationID: "discovery-chain:" + dbUID.String(),
						Result: &structs.DiscoveryChainResponse{
							Chain: dbChain1,
						},
					},
				})
			},
		},
		{
			name: "lambda-connect-proxy-with-terminating-gateway-upstream",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, nil, []proxycfg.UpdateEvent{
					{
						CorrelationID: "discovery-chain:" + dbUID.String(),
						Result: &structs.DiscoveryChainResponse{
							Chain: dbChain1,
						},
					},
					{
						CorrelationID: "upstream-target:" + dbChain1.ID() + ":" + dbUID.String(),
						Result: &structs.IndexedCheckServiceNodes{
							// upstreamNodes is set up with service kind terminating gateway, so this upstream should not be patched.
							Nodes: upstreamNodes,
						},
					},
				})
			},
		},
		{
			name: "lambda-connect-proxy-opposite-meta",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, nil, []proxycfg.UpdateEvent{
					{
						CorrelationID: "discovery-chain:" + dbUID.String(),
						Result: &structs.DiscoveryChainResponse{
							Chain: dbChain2,
						},
					},
				})
			},
		},
		{
			name: "lambda-terminating-gateway",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaService(t, nil)
			},
		},
		{
			name:   "lambda-terminating-gateway-with-service-resolvers",
			create: proxycfg.TestConfigSnapshotTerminatingGatewayEnterpriseWithLambdaServiceAndServiceResolvers,
		},
		{
			name: "wasm-http-local-file",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]interface{}{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = makeWasmEnvoyExtension("http", "inbound", "local")
				}, nil)
			},
		},
		{
			name: "wasm-http-remote-file",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]interface{}{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = makeWasmEnvoyExtension("http", "inbound", "remote")
				}, nil)
			},
		},
		{
			name: "wasm-tcp-local-file",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]interface{}{"protocol": "tcp"}
					ns.Proxy.EnvoyExtensions = makeWasmEnvoyExtension("tcp", "inbound", "local")
				}, nil)
			},
		},
		{
			name: "wasm-tcp-remote-file",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]interface{}{"protocol": "tcp"}
					ns.Proxy.EnvoyExtensions = makeWasmEnvoyExtension("tcp", "inbound", "remote")
				}, nil)
			},
		},
		{
			name: "wasm-tcp-local-file-outbound",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]interface{}{"protocol": "tcp"}
					ns.Proxy.EnvoyExtensions = makeWasmEnvoyExtension("tcp", "outbound", "local")
				}, nil)
			},
		},
		{
			name: "wasm-tcp-remote-file-outbound",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]interface{}{"protocol": "tcp"}
					ns.Proxy.EnvoyExtensions = makeWasmEnvoyExtension("tcp", "outbound", "remote")
				}, nil)
			},
		},
		{
			// Insert an HTTP ext_authz filter at the start of the filter chain with the default gRPC config options.
			name: "ext-authz-http-local-grpc-service",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = makeExtAuthzEnvoyExtension(
						"grpc",
						"enterprise=true",
						"dest=local",
					)
				}, nil)
			},
		},
		{
			// Insert an ext_authz HTTP filter after all the header_to_metadata filters, with the default HTTP config options.
			name: "ext-authz-http-local-http-service",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = makeExtAuthzEnvoyExtension(
						"http",
						"enterprise=true",
						"dest=local",
						"insert=AfterLastMatch:envoy.filters.http.header_to_metadata",
					)
				}, nil)
			},
		},
		{
			// Insert an ext_authz HTTP filter before the router filter, specifying all gRPC config options.
			name: "ext-authz-http-upstream-grpc-service",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = makeExtAuthzEnvoyExtension(
						"grpc",
						"enterprise=true",
						"required=true",
						"dest=upstream",
						"insert=BeforeFirstMatch:envoy.filters.http.router",
						"config-type=full",
					)
				}, nil)
			},
		},
		{
			// Insert an ext_authz HTTP filter after intentions, specifying all HTTP config options.
			name: "ext-authz-http-upstream-http-service",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = makeExtAuthzEnvoyExtension(
						"http",
						"enterprise=true",
						"required=true",
						"dest=upstream",
						"insert=AfterLastMatch:envoy.filters.http.rbac",
						"config-type=full",
					)
				}, nil)
			},
		},
		{
			// Insert an ext_authz TCP filter at the start of the filter chain, with the default gRPC config options.
			name: "ext-authz-tcp-local-grpc-service",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "tcp"}
					ns.Proxy.EnvoyExtensions = makeExtAuthzEnvoyExtension("grpc", "enterprise=true")
				}, nil)
			},
		},
		{
			// Insert an ext_authz TCP filter after intentions, specifying all gRPC config options.
			name: "ext-authz-tcp-upstream-grpc-service",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "tcp"}
					ns.Proxy.EnvoyExtensions = makeExtAuthzEnvoyExtension(
						"grpc",
						"enterprise=true",
						"required=true",
						"dest=upstream",
						"insert=AfterLastMatch:envoy.filters.network.rbac",
						"config-type=full",
					)
				}, nil)
			},
		},
		{
			name: "http-local-ratelimit",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = []structs.EnvoyExtension{
						{
							Name: localratelimiter.Name,
							Arguments: map[string]any{
								"Local": map[string]any{
									"RequestsPerSecond":       1111,
									"RequestsMaxBurst":        2222,
									"RequestsPercentEnabled":  100,
									"RequestsPercentEnforced": 100,
									"Routes": []map[string]any{
										{
											"PathPrefix":              "/admin",
											"RequestsPerSecond":       3333,
											"RequestsMaxBurst":        4444,
											"RequestsPercentEnabled":  100,
											"RequestsPercentEnforced": 100,
										},
									},
								},
							},
							Required: true,
						},
					}
				}, nil)
			},
		},
		{
			// Insert a fault injection filter with Abort HTTP behavior set
			name: "fault-injection-abort-http",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = []structs.EnvoyExtension{
						{
							Name: faultinjection.Name,
							Arguments: map[string]any{
								"Config": map[string]any{
									"Abort": map[string]any{
										"HTTPStatus": 500,
										"Percentage": 10,
									},
								},
							},
							Required: true,
						},
					}
				}, nil)
			},
		},
		{
			// Insert a fault injection filter with Abort gRPC behavior set
			name: "fault-injection-abort-grpc",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "grpc"}
					ns.Proxy.EnvoyExtensions = []structs.EnvoyExtension{
						{
							Name: faultinjection.Name,
							Arguments: map[string]any{
								"Config": map[string]any{
									"Abort": map[string]any{
										// status INTERNAL
										"GRPCStatus": 13,
										"Percentage": 10,
									},
								},
							},
							Required: true,
						},
					}
				}, nil)
			},
		},
		{
			// Insert a fault injection filter with Delay behavior set
			name: "fault-injection-delay",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = []structs.EnvoyExtension{
						{
							Name: faultinjection.Name,
							Arguments: map[string]any{
								"Config": map[string]any{
									"Delay": map[string]any{
										"Duration":   500,
										"Percentage": 10,
									},
								},
							},
							Required: true,
						},
					}
				}, nil)
			},
		},
		{
			// Insert a fault injection filter with Bandwidth behavior set
			name: "fault-injection-bandwidth",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = []structs.EnvoyExtension{
						{
							Name: faultinjection.Name,
							Arguments: map[string]any{
								"Config": map[string]any{
									"Bandwidth": map[string]any{
										"Limit":      500,
										"Percentage": 10,
									},
								},
							},
							Required: true,
						},
					}
				}, nil)
			},
		},
		{
			// Insert a fault injection filter with Abort, Delay, and Bandwidth behavior set
			name: "fault-injection-all",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, false, func(ns *structs.NodeService) {
					ns.Proxy.Config = map[string]any{"protocol": "http"}
					ns.Proxy.EnvoyExtensions = []structs.EnvoyExtension{
						{
							Name: faultinjection.Name,
							Arguments: map[string]any{
								"Config": map[string]any{
									"Abort": map[string]any{
										"HTTPStatus": 500,
										"Percentage": 10,
									},
									"Delay": map[string]any{
										"Duration":   500,
										"Percentage": 10,
									},
									"Bandwidth": map[string]any{
										"Limit":      500,
										"Percentage": 10,
									},
								},
							},
							Required: true,
						},
					}
				}, nil)
			},
		},
	}

	latestEnvoyVersion := xdscommon.EnvoyVersions[0]
	for _, envoyVersion := range xdscommon.EnvoyVersions {
		parsedEnvoyVersion, _ := goversion.NewVersion(envoyVersion)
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

					g := NewResourceGenerator(testutil.Logger(t), nil, false)
					g.ProxyFeatures = sf

					res, err := g.AllResourcesFromSnapshot(snap)
					require.NoError(t, err)

					indexedResources := xdscommon.IndexResources(g.Logger, res)

					cfgs := extensionruntime.GetRuntimeConfigurations(snap)
					for _, extensions := range cfgs {
						for _, ext := range extensions {
							indexedResources, err = validateAndApplyEnvoyExtension(hclog.NewNullLogger(), snap, indexedResources, ext, parsedEnvoyVersion, consulVersion)
							require.NoError(t, err)
						}
					}

					entities := []struct {
						name   string
						key    string
						sorter func([]proto.Message) func(int, int) bool
					}{
						{
							name: "clusters",
							key:  xdscommon.ClusterType,
							sorter: func(msgs []proto.Message) func(int, int) bool {
								return func(i, j int) bool {
									return msgs[i].(*envoy_cluster_v3.Cluster).Name < msgs[j].(*envoy_cluster_v3.Cluster).Name
								}
							},
						},
						{
							name: "listeners",
							key:  xdscommon.ListenerType,
							sorter: func(msgs []proto.Message) func(int, int) bool {
								return func(i, j int) bool {
									return msgs[i].(*envoy_listener_v3.Listener).Name < msgs[j].(*envoy_listener_v3.Listener).Name
								}
							},
						},
						{
							name: "routes",
							key:  xdscommon.RouteType,
							sorter: func(msgs []proto.Message) func(int, int) bool {
								return func(i, j int) bool {
									return msgs[i].(*envoy_route_v3.RouteConfiguration).Name < msgs[j].(*envoy_route_v3.RouteConfiguration).Name
								}
							},
						},
						{
							name: "endpoints",
							key:  xdscommon.EndpointType,
							sorter: func(msgs []proto.Message) func(int, int) bool {
								return func(i, j int) bool {
									return msgs[i].(*envoy_endpoint_v3.ClusterLoadAssignment).ClusterName < msgs[j].(*envoy_endpoint_v3.ClusterLoadAssignment).ClusterName
								}
							},
						},
					}

					for _, entity := range entities {
						var msgs []proto.Message
						for _, e := range indexedResources.Index[entity.key] {
							msgs = append(msgs, e)
						}

						sort.Slice(msgs, entity.sorter(msgs))
						r, err := response.CreateResponse(entity.key, "00000001", "00000001", msgs)
						require.NoError(t, err)

						t.Run(entity.name, func(t *testing.T) {
							gotJSON := protoToJSON(t, r)

							require.JSONEq(t, goldenEnvoy(t,
								filepath.Join("builtin_extension", entity.name, "enterprise-"+tt.name),
								envoyVersion, latestEnvoyVersion, gotJSON), gotJSON)
						})
					}
				})
			}
		})
	}
}
