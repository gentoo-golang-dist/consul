//go:build consulent
// +build consulent

package xds

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	envoy_endpoint_v3 "github.com/envoyproxy/go-control-plane/envoy/config/endpoint/v3"
	"github.com/hashicorp/consul/agent/xds/testcommon"

	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/consul/sdk/testutil"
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
	}

	for _, c := range tcs {
		variation := c.variation
		tests = append(tests,
			endpointTestCase{
				name: c.name,
				create: func(t testinf.T) *proxycfg.ConfigSnapshot {
					return proxycfg.TestConfigSnapshotDiscoveryChain(t, variation, false, nil, nil)
				},
			},
			endpointTestCase{
				name: fmt.Sprintf("%s-non-default-ap-ns", c.name),
				create: func(t testinf.T) *proxycfg.ConfigSnapshot {
					return proxycfg.TestConfigSnapshotDiscoveryChain(t, variation, true, nil, nil)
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
					r, err := createResponse(xdscommon.EndpointType, "00000001", "00000001", endpoints)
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
