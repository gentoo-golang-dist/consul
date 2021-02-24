// +build consulent

package xds

import (
	"path/filepath"
	"sort"
	"testing"

	envoy "github.com/envoyproxy/go-control-plane/envoy/api/v2"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/xds/proxysupport"
	"github.com/hashicorp/consul/sdk/testutil"
	testinf "github.com/mitchellh/go-testing-interface"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type mockCheckFetcher struct {
	mock.Mock
}

func (m *mockCheckFetcher) ServiceHTTPBasedChecks(serviceID structs.ServiceID) []structs.CheckType {
	ret := m.Called(serviceID)
	return ret.Get(0).([]structs.CheckType)
}

func TestListenersFromSnapshot_Enterprise(t *testing.T) {

	tests := []struct {
		name   string
		create func(t testinf.T) *proxycfg.ConfigSnapshot
		// Setup is called before the test starts. It is passed the snapshot from
		// TestConfigSnapshot and is allowed to modify it in any way to setup the
		// test input.
		setup              func(snap *proxycfg.ConfigSnapshot, fetcher *mockCheckFetcher)
		overrideGoldenName string
	}{
		{
			// currently the only enterprise specific thing that happens in the listeners
			// is that we need to retrieve the health checks associated with the
			// destination service. Arguably this should really be done within the proxycfg
			// package with setting up a watch. For now though this ensures that the right
			// service id with the correct namespace is used in the check fetcher request.
			name:   "enterprise-expose-paths-from-checks",
			create: proxycfg.TestConfigSnapshotExposeConfig,
			setup: func(snap *proxycfg.ConfigSnapshot, fetcher *mockCheckFetcher) {
				snap.ProxyID.EnterpriseMeta.Namespace = "foo"
				snap.Proxy.Expose.Checks = true
				fetcher.On("ServiceHTTPBasedChecks", structs.NewServiceID("web", &snap.ProxyID.EnterpriseMeta)).Return([]structs.CheckType{})
			},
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
					// golder files for every test case and so not be any use!
					if snap.ConnectProxy.Leaf != nil {
						snap.ConnectProxy.Leaf.CertPEM = loadTestResource(t, "test-leaf-cert")
						snap.ConnectProxy.Leaf.PrivateKeyPEM = loadTestResource(t, "test-leaf-key")
					}
					if snap.Roots != nil {
						snap.Roots.Roots[0].RootCert = loadTestResource(t, "test-root-cert")
					}

					fetcher := &mockCheckFetcher{}

					if tt.setup != nil {
						tt.setup(snap, fetcher)
					}

					// Need server just for logger dependency
					logger := testutil.Logger(t)
					s := Server{
						Logger:       logger,
						CheckFetcher: fetcher,
					}

					cInfo := connectionInfo{
						Token:         "my-token",
						ProxyFeatures: sf,
					}
					listeners, err := s.listenersFromSnapshot(cInfo, snap)
					sort.Slice(listeners, func(i, j int) bool {
						return listeners[i].(*envoy.Listener).Name < listeners[j].(*envoy.Listener).Name
					})

					require.NoError(err)
					r, err := createResponse(ListenerType, "00000001", "00000001", listeners)
					require.NoError(err)

					gotJSON := responseToJSON(t, r)

					gName := tt.name
					if tt.overrideGoldenName != "" {
						gName = tt.overrideGoldenName
					}

					require.JSONEq(goldenEnvoy(t, filepath.Join("listeners", gName), envoyVersion, latestEnvoyVersion, gotJSON), gotJSON)

					fetcher.AssertExpectations(t)
				})
			}
		})
	}
}
