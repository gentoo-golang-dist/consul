//go:build consulent
// +build consulent

package consul

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
)

// The only differences to the RPC endpoint for enterprise are that
// the EvaluateInNamespace argument is now taken into account doing
// ACL enforcement and that the namespace gets defaulted here now
// if unset in the original request. Therefore this test will only
// exercise those feature. Full RPC endpoint test will be done
// for the shared OSS tests and other discovery chain tests
// will be handled in the Compiler tests.
func TestDiscoveryChainEndpoint_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// initialize the foo & bar namespaces
	_, err := upsertTestCustomizedNamespace(codec, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)
	_, err = upsertTestCustomizedNamespace(codec, TestDefaultInitialManagementToken, "dc1", "bar", nil)
	require.NoError(t, err)

	// create the foo and bar tokens.
	denyToken, err := upsertTestNamespacedTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", "bar", `service_prefix "" { policy = "read" }`)
	require.NoError(t, err)
	allowToken, err := upsertTestNamespacedTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", "foo", `service_prefix "" { policy = "read" }`)
	require.NoError(t, err)

	getChain := func(args *structs.DiscoveryChainRequest) (*structs.DiscoveryChainResponse, error) {
		resp := structs.DiscoveryChainResponse{}
		err := msgpackrpc.CallWithCodec(codec, "DiscoveryChain.Get", &args, &resp)
		if err != nil {
			return nil, err
		}
		// clear fields that we don't care about
		resp.QueryMeta = structs.QueryMeta{}
		return &resp, nil
	}

	newTarget := func(opts structs.DiscoveryTargetOpts) *structs.DiscoveryTarget {
		t := structs.NewDiscoveryTarget(opts)
		t.SNI = connect.TargetSNI(t, connect.TestClusterID+".consul")
		t.Name = t.SNI
		t.ConnectTimeout = 5 * time.Second // default
		return t
	}

	//TODO (partition): test with non default partition when ACL are partitioned
	expected := &structs.DiscoveryChainResponse{
		Chain: &structs.CompiledDiscoveryChain{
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
					Service:    "web",
					Namespace:  "foo",
					Partition:  "default",
					Datacenter: "dc1",
				}),
			},
		},
	}

	t.Run("permission-denied", func(t *testing.T) {
		_, err := getChain(&structs.DiscoveryChainRequest{
			Name:                 "web",
			EvaluateInNamespace:  "foo",
			EvaluateInPartition:  "default",
			EvaluateInDatacenter: "dc1",
			Datacenter:           "dc1",
			QueryOptions:         structs.QueryOptions{Token: denyToken.SecretID},
		})

		require.Error(t, err)
		require.True(t, acl.IsErrPermissionDenied(err))
	})

	t.Run("allowed", func(t *testing.T) {
		resp, err := getChain(&structs.DiscoveryChainRequest{
			Name:                 "web",
			EvaluateInNamespace:  "foo",
			EvaluateInPartition:  "default",
			EvaluateInDatacenter: "dc1",
			Datacenter:           "dc1",
			QueryOptions:         structs.QueryOptions{Token: allowToken.SecretID},
		})

		require.NoError(t, err)
		require.Equal(t, expected, resp)
	})

	t.Run("ns-inference", func(t *testing.T) {
		resp, err := getChain(&structs.DiscoveryChainRequest{
			Name: "web",
			// explicitly not setting the EvaluateInNamespace/EvaluateInPartition field so
			// that the RPC endpoint can default it for us from the token.
			EvaluateInDatacenter: "dc1",
			Datacenter:           "dc1",
			QueryOptions:         structs.QueryOptions{Token: allowToken.SecretID},
		})

		require.NoError(t, err)
		require.Equal(t, expected, resp)
	})
}
