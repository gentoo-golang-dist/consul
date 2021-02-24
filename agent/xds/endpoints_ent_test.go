// +build consulent

package xds

import (
	"path/filepath"
	"sort"
	"testing"

	envoy "github.com/envoyproxy/go-control-plane/envoy/api/v2"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/xds/proxysupport"
	"github.com/hashicorp/consul/sdk/testutil"
	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/require"
)

func Test_endpointsFromSnapshot_Enterprise(t *testing.T) {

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
			// this test is really just ensuring that the cluster names
			// get created with the namespaces instead of "default"
			name:   "enterprise-mesh-gateway",
			create: proxycfg.TestConfigSnapshotMeshGateway_Enterprise,
			setup:  nil,
		},
		{
			// this test is really just ensuring that the cluster names
			// get created with the namespaces instead of "default"
			name:   "enterprise-proxy-namespaced",
			create: proxycfg.TestConfigSnapshot_Enterprise,
			setup:  nil,
		},
	}

	latestEnvoyVersion := proxysupport.EnvoyVersions[0]
	for _, envoyVersion := range proxysupport.EnvoyVersions {
		sf, err := determineSupportedProxyFeaturesFromString(envoyVersion)
		require.NoError(t, err)
		t.Run("envoy-"+envoyVersion, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					require := require.New(t)

					// Sanity check default with no overrides first
					snap := tt.create(t)

					// We need to replace the TLS certs with deterministic ones to make golden
					// files workable. Note we don't update these otherwise they'd change
					// golden files for every test case and so not be any use!
					if snap.ConnectProxy.Leaf != nil {
						snap.ConnectProxy.Leaf.CertPEM = loadTestResource(t, "test-leaf-cert")
						snap.ConnectProxy.Leaf.PrivateKeyPEM = loadTestResource(t, "test-leaf-key")
					}
					if snap.Roots != nil {
						snap.Roots.Roots[0].RootCert = loadTestResource(t, "test-root-cert")
					}

					if tt.setup != nil {
						tt.setup(snap)
					}

					// Need server just for logger dependency
					logger := testutil.Logger(t)
					s := Server{
						Logger: logger,
					}

					cInfo := connectionInfo{
						Token:         "my-token",
						ProxyFeatures: sf,
					}
					endpoints, err := s.endpointsFromSnapshot(cInfo, snap)
					sort.Slice(endpoints, func(i, j int) bool {
						return endpoints[i].(*envoy.ClusterLoadAssignment).ClusterName < endpoints[j].(*envoy.ClusterLoadAssignment).ClusterName
					})
					require.NoError(err)
					r, err := createResponse(EndpointType, "00000001", "00000001", endpoints)
					require.NoError(err)

					gotJSON := responseToJSON(t, r)

					gName := tt.name
					if tt.overrideGoldenName != "" {
						gName = tt.overrideGoldenName
					}

					require.JSONEq(goldenEnvoy(t, filepath.Join("endpoints", gName), envoyVersion, latestEnvoyVersion, gotJSON), gotJSON)
				})
			}
		})
	}
}
