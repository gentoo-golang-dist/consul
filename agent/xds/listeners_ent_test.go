// +build consulent

package xds

import (
	"path/filepath"
	"sort"
	"testing"

	envoy_listener_v3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"

	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/xds/proxysupport"
	"github.com/hashicorp/consul/lib/stringslice"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestListenersFromSnapshot_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	tests := []struct {
		name   string
		create func(t testinf.T) *proxycfg.ConfigSnapshot
		// Setup is called before the test starts. It is passed the snapshot from
		// TestConfigSnapshot and is allowed to modify it in any way to setup the
		// test input.
		setup              func(snap *proxycfg.ConfigSnapshot)
		overrideGoldenName string
		serverSetup        func(*Server)
		generatorSetup     func(*ResourceGenerator)
	}{
		{
			name:   "enterprise-mesh-gateway-partitioned",
			create: proxycfg.TestConfigSnapshotMeshGateway_Partitions,
			setup:  nil,
		},
		{
			name:   "enterprise-proxy-cross-partition-mgw",
			create: proxycfg.TestConfigSnapshot_Partitions,
		},
		{
			// currently the only enterprise specific thing that happens in the listeners
			// is that we need to retrieve the health checks associated with the
			// destination service. Arguably this should really be done within the proxycfg
			// package with setting up a watch. For now though this ensures that the right
			// service id with the correct namespace is used in the check fetcher request.
			name:   "enterprise-expose-paths-from-checks",
			create: proxycfg.TestConfigSnapshotExposeConfig,
			setup: func(snap *proxycfg.ConfigSnapshot) {
				snap.ProxyID.EnterpriseMeta.Namespace = "foo"
				snap.Proxy.Expose.Checks = true
			},
			generatorSetup: func(g *ResourceGenerator) {
				g.CheckFetcher = httpCheckFetcherFunc(func(sid structs.ServiceID) []structs.CheckType {
					entMeta := structs.NewEnterpriseMetaInDefaultPartition("foo")
					if sid != structs.NewServiceID("web", &entMeta) {
						return nil
					}
					return []structs.CheckType{}
				})
			},
			serverSetup: func(s *Server) {
				s.CheckFetcher = httpCheckFetcherFunc(func(sid structs.ServiceID) []structs.CheckType {
					entMeta := structs.NewEnterpriseMetaInDefaultPartition("foo")
					if sid != structs.NewServiceID("web", &entMeta) {
						return nil
					}
					return []structs.CheckType{}
				})
			},
		},
		{
			// Verify the SDS configuration for ingress actually handles namespaces
			// properly.
			name: "enterprise-ingress-with-sds-namespace-kitchen-sink",
			// Test gateway is in default namespace
			create: proxycfg.TestConfigSnapshotIngressWithGatewaySDS,
			setup: func(snap *proxycfg.ConfigSnapshot) {
				// Disable GW-level defaults so we can test only service-level
				snap.IngressGateway.TLSConfig.SDS = nil

				// Setup http listeners, one multiple services with SDS
				snap.IngressGateway.Upstreams = map[proxycfg.IngressListenerKey]structs.Upstreams{
					{Protocol: "http", Port: 8080}: {
						{
							DestinationName:      "s1",
							DestinationNamespace: "ns1",
							LocalBindPort:        8080,
						},
						{
							DestinationName: "s1",
							// Default namespace
							LocalBindPort: 8080,
						},
						{
							DestinationName:      "s2",
							DestinationNamespace: "ns2",
							LocalBindPort:        8080,
						},
					},
				}
				snap.IngressGateway.Listeners = map[proxycfg.IngressListenerKey]structs.IngressListener{
					{Protocol: "http", Port: 8080}: {
						Port: 8080,
						Services: []structs.IngressService{
							{
								Name:           "s1",
								EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
								Hosts:          []string{"s1.example.com"},
								TLS: &structs.GatewayServiceTLSConfig{
									SDS: &structs.GatewayTLSSDSConfig{
										ClusterName:  "sds-cluster-1",
										CertResource: "s1.example.com-cert",
									},
								},
							},
							{
								Name:  "s1",
								Hosts: []string{"s1.example.com"},
								TLS: &structs.GatewayServiceTLSConfig{
									SDS: &structs.GatewayTLSSDSConfig{
										ClusterName:  "sds-cluster-1",
										CertResource: "s1.example.com-cert",
									},
								},
							},
							{
								Name:           "s2",
								EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns2"},
								// s2 uses the default listener cert
							},
						},
						TLS: &structs.GatewayTLSConfig{
							SDS: &structs.GatewayTLSSDSConfig{
								ClusterName:  "sds-cluster-2",
								CertResource: "*.example.com-cert",
							},
						},
					},
				}
			},
		},
	}

	latestEnvoyVersion := proxysupport.EnvoyVersions[0]
	latestEnvoyVersion_v2 := proxysupport.EnvoyVersionsV2[0]
	for _, envoyVersion := range proxysupport.EnvoyVersions {
		sf, err := determineSupportedProxyFeaturesFromString(envoyVersion)
		require.NoError(t, err)
		t.Run("envoy-"+envoyVersion, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					// Sanity check default with no overrides first
					snap := tt.create(t)

					// We need to replace the TLS certs with deterministic ones to make golden
					// files workable. Note we don't update these otherwise they'd change
					// golder files for every test case and so not be any use!
					setupTLSRootsAndLeaf(t, snap)

					if tt.setup != nil {
						tt.setup(snap)
					}

					// Need server just for logger dependency
					g := newResourceGenerator(testutil.Logger(t), nil, nil, false)
					g.ProxyFeatures = sf
					if tt.generatorSetup != nil {
						tt.generatorSetup(g)
					}

					listeners, err := g.listenersFromSnapshot(snap)
					require.NoError(t, err)

					// The order of listeners returned via LDS isn't relevant, so it's safe
					// to sort these for the purposes of test comparisons.
					sort.Slice(listeners, func(i, j int) bool {
						return listeners[i].(*envoy_listener_v3.Listener).Name < listeners[j].(*envoy_listener_v3.Listener).Name
					})

					r, err := createResponse(ListenerType, "00000001", "00000001", listeners)
					require.NoError(t, err)

					t.Run("current", func(t *testing.T) {
						gotJSON := protoToJSON(t, r)

						gName := tt.name
						if tt.overrideGoldenName != "" {
							gName = tt.overrideGoldenName
						}

						require.JSONEq(t, goldenEnvoy(t, filepath.Join("listeners", gName), envoyVersion, latestEnvoyVersion, gotJSON), gotJSON)
					})

					t.Run("v2-compat", func(t *testing.T) {
						if !stringslice.Contains(proxysupport.EnvoyVersionsV2, envoyVersion) {
							t.Skip()
						}
						respV2, err := convertDiscoveryResponseToV2(r)
						require.NoError(t, err)

						gotJSON := protoToJSON(t, respV2)

						gName := tt.name
						if tt.overrideGoldenName != "" {
							gName = tt.overrideGoldenName
						}

						gName += ".v2compat"

						// It's easy to miss a new type that encodes a version from just
						// looking at the golden files so lets make it an error here. If
						// there are ever false positives we can maybe include an allow list
						// here as it seems safer to assume something was missed than to
						// assume we'll notice the golden file being wrong. Note the first
						// one matches both resourceApiVersion and transportApiVersion. I
						// left it as a suffix in case there are other field names that
						// follow that convention now or in the future.
						require.NotContains(t, gotJSON, `ApiVersion": "V3"`)
						require.NotContains(t, gotJSON, `type.googleapis.com/envoy.api.v3`)

						require.JSONEq(t, goldenEnvoy(t, filepath.Join("listeners", gName), envoyVersion, latestEnvoyVersion_v2, gotJSON), gotJSON)
					})
				})
			}
		})
	}
}
