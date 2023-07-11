//go:build consulent
// +build consulent

package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
)

// the only enterprise specific behavior in this endpoint is parsing the
// namespace query param and header and assigning it to the EvaluateInNamespace
// parameter on the RPC request. Therefore this test is limited to ensuring
// that the parameter is parsed accordingly. It is not exhaustive of the
// discovery chain behavior as that will be covered with the unit tests
// for the RPC endpoint (ACLs) and the discovery chain compilation or graph
// validation unit tests.
func TestDiscoveryChainRead_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	newTarget := func(opts structs.DiscoveryTargetOpts) *structs.DiscoveryTarget {
		if opts.Datacenter == "" {
			opts.Datacenter = "dc1"
		}
		t := structs.NewDiscoveryTarget(opts)
		t.SNI = connect.TargetSNI(t, connect.TestClusterID+".consul")
		t.Name = t.SNI
		t.ConnectTimeout = 5 * time.Second // default
		return t
	}

	t.Run("invalid-namespace", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/discovery-chain/web?ns=*", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()

		_, err = a.srv.DiscoveryChainRead(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot use a wildcard namespace with this endpoint")
	})

	t.Run("invalid-partition", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/discovery-chain/web?partition=*", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()

		_, err = a.srv.DiscoveryChainRead(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot use a wildcard partition with this endpoint")
	})

	t.Run("valid-namespace", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/discovery-chain/web?ns=foo", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()

		obj, err := a.srv.DiscoveryChainRead(resp, req)
		require.NoError(t, err)

		chain, ok := obj.(discoveryChainReadResponse)
		require.True(t, ok)

		expect := &structs.CompiledDiscoveryChain{
			ServiceName: "web",
			Namespace:   "foo",
			Partition:   "default",
			Datacenter:  "dc1",
			Protocol:    "tcp",
			Default:     true,
			StartNode:   "resolver:web.foo.default.dc1",
			Nodes: map[string]*structs.DiscoveryGraphNode{
				"resolver:web.foo.default.dc1": {
					Type: structs.DiscoveryGraphNodeTypeResolver,
					Name: "web.foo.default.dc1",
					Resolver: &structs.DiscoveryResolver{
						Default:        true,
						ConnectTimeout: 5 * time.Second,
						Target:         "web.foo.default.dc1",
					},
				},
			},
			Targets: map[string]*structs.DiscoveryTarget{
				"web.foo.default.dc1": newTarget(structs.DiscoveryTargetOpts{
					Service:   "web",
					Namespace: "foo",
					Partition: "default",
				}),
			},
		}
		require.Equal(t, expect, chain.Chain)
	})

	t.Run("valid-partition", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/discovery-chain/web?ns=foo&partition=foo-part", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()

		obj, err := a.srv.DiscoveryChainRead(resp, req)
		require.NoError(t, err)

		chain, ok := obj.(discoveryChainReadResponse)
		require.True(t, ok)

		expect := &structs.CompiledDiscoveryChain{
			ServiceName: "web",
			Namespace:   "foo",
			Partition:   "foo-part",
			Datacenter:  "dc1",
			Protocol:    "tcp",
			Default:     true,
			StartNode:   "resolver:web.foo.foo-part.dc1",
			Nodes: map[string]*structs.DiscoveryGraphNode{
				"resolver:web.foo.foo-part.dc1": {
					Type: structs.DiscoveryGraphNodeTypeResolver,
					Name: "web.foo.foo-part.dc1",
					Resolver: &structs.DiscoveryResolver{
						Default:        true,
						ConnectTimeout: 5 * time.Second,
						Target:         "web.foo.foo-part.dc1",
					},
				},
			},
			Targets: map[string]*structs.DiscoveryTarget{
				"web.foo.foo-part.dc1": newTarget(structs.DiscoveryTargetOpts{
					Service:   "web",
					Namespace: "foo",
					Partition: "foo-part",
				}),
			},
		}
		require.Equal(t, expect, chain.Chain)
	})
}
