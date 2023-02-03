//go:build consulent
// +build consulent

package xds

import (
	"path/filepath"
	"sort"
	"testing"

	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	"github.com/hashicorp/consul/agent/xds/testcommon"

	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/xds/proxysupport"
	"github.com/hashicorp/consul/agent/xds/xdscommon"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestRoutesFromSnapshot_Enterprise(t *testing.T) {
	// TODO: we should move all of these to getEnterpriseGoldenTestCases
	// eventually to test all of the xDS types at once with the same input,
	// just as it would be triggered by our xDS server.
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	tests := []struct {
		name               string
		create             func(t testinf.T) *proxycfg.ConfigSnapshot
		overrideGoldenName string
	}{
		{
			name: "enterprise-ingress-with-sds-service-level-mixed-tls",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshotIngressGatewayWithChain(t, "sds-service-level-mixed-tls",
					&acl.EnterpriseMeta{Namespace: "ns1"}, // web
					&acl.EnterpriseMeta{},
				)
			},
		},
		{
			name:   "enterprise-ingress-partitioned",
			create: proxycfg.TestConfigSnapshotIngress_Enterprise,
		},
	}

	latestEnvoyVersion := proxysupport.EnvoyVersions[0]
	for _, envoyVersion := range proxysupport.EnvoyVersions {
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

					routes, err := g.routesFromSnapshot(snap)
					require.NoError(t, err)

					sort.Slice(routes, func(i, j int) bool {
						return routes[i].(*envoy_route_v3.RouteConfiguration).Name < routes[j].(*envoy_route_v3.RouteConfiguration).Name
					})
					r, err := createResponse(xdscommon.RouteType, "00000001", "00000001", routes)
					require.NoError(t, err)

					t.Run("current", func(t *testing.T) {
						gotJSON := protoToJSON(t, r)

						gName := tt.name
						if tt.overrideGoldenName != "" {
							gName = tt.overrideGoldenName
						}

						require.JSONEq(t, goldenEnvoy(t, filepath.Join("routes", gName), envoyVersion, latestEnvoyVersion, gotJSON), gotJSON)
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
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "n1",
						},
					},
					{
						Name: "*",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "n2",
						},
					},
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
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
				EnterpriseMeta: acl.EnterpriseMeta{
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
