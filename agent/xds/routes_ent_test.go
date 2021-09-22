// +build consulent

package xds

import (
	"path/filepath"
	"sort"
	"testing"

	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"

	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/xds/proxysupport"
	"github.com/hashicorp/consul/lib/stringslice"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestRoutesFromSnapshot_Enterprise(t *testing.T) {

	tests := []struct {
		name   string
		create func(t testinf.T) *proxycfg.ConfigSnapshot
		// Setup is called before the test starts. It is passed the snapshot from
		// create func and is allowed to modify it in any way to setup the
		// test input.
		setup              func(snap *proxycfg.ConfigSnapshot)
		overrideGoldenName string
	}{
		{
			name:   "enterprise-ingress-with-sds-service-level-mixed-tls",
			create: proxycfg.TestConfigSnapshotIngressWithRouter,
			setup: setupIngressWithTwoHTTPServices(t, ingressSDSOpts{
				listenerSDS: false,
				// Web needs a separate route as it has custom filter chain but foo
				// should use default route for listener.
				webSDS: true,
				fooSDS: false,
				entMetas: map[string]*structs.EnterpriseMeta{
					"web": {
						Namespace: "ns1",
						// Default partition
					},
					"foo": {
						// Default namespace/partition
					},
				},
			}),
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
					// golden files for every test case and so not be any use!
					setupTLSRootsAndLeaf(t, snap)

					if tt.setup != nil {
						tt.setup(snap)
					}

					g := newResourceGenerator(testutil.Logger(t), nil, nil, false)
					g.ProxyFeatures = sf

					routes, err := g.routesFromSnapshot(snap)
					require.NoError(t, err)

					sort.Slice(routes, func(i, j int) bool {
						return routes[i].(*envoy_route_v3.RouteConfiguration).Name < routes[j].(*envoy_route_v3.RouteConfiguration).Name
					})
					r, err := createResponse(RouteType, "00000001", "00000001", routes)
					require.NoError(t, err)

					t.Run("current", func(t *testing.T) {
						gotJSON := protoToJSON(t, r)

						gName := tt.name
						if tt.overrideGoldenName != "" {
							gName = tt.overrideGoldenName
						}

						require.JSONEq(t, goldenEnvoy(t, filepath.Join("routes", gName), envoyVersion, latestEnvoyVersion, gotJSON), gotJSON)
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

						require.JSONEq(t, goldenEnvoy(t, filepath.Join("routes", gName), envoyVersion, latestEnvoyVersion_v2, gotJSON), gotJSON)
					})
				})
			}
		})
	}
}

// TestFindIngressServiceMatchingUpstream had a subtle bug that was particularly
// complex to setup in the test above as it only occurs if there is a namespace
// wildcard service that matches the upstream being searched for and only if it
// wasn't the last item in the service list. Rather than an elaborate set of
// fixtures to simulate this above, just unit test this one scenario directly.
func TestFindIngressServiceMatchingUpstream(t *testing.T) {
	type testCase struct {
		name     string
		listener structs.IngressListener
		u        structs.Upstream
		want     *structs.IngressService
	}

	cases := []testCase{
		{
			name: "wildcard match not-at-the end",
			listener: structs.IngressListener{
				Services: []structs.IngressService{
					{
						Name: "foo",
						EnterpriseMeta: structs.EnterpriseMeta{
							Namespace: "n1",
						},
					},
					{
						Name: "*",
						EnterpriseMeta: structs.EnterpriseMeta{
							Namespace: "n2",
						},
					},
					{
						Name: "foo",
						EnterpriseMeta: structs.EnterpriseMeta{
							Namespace: "n3",
						},
					},
				},
			},
			u: structs.Upstream{
				// Should match the wildcard for n2 despite being same name as other
				// explicit entries.
				DestinationName:      "foo",
				DestinationNamespace: "n2",
			},
			want: &structs.IngressService{
				Name: "*",
				EnterpriseMeta: structs.EnterpriseMeta{
					Namespace: "n2",
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := findIngressServiceMatchingUpstream(tc.listener, tc.u)
			require.Equal(t, tc.want, got)
		})
	}
}
