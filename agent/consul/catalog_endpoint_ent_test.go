// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"
)

func TestCatalog_Enterprise_InferNamespace(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	masterToken := "4c24fa41-31e6-4088-b93e-4d4b0049e005"

	dir, srv := testServerWithConfig(t, func(c *Config) {
		c.ACLDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = masterToken
		c.ACLDefaultPolicy = "deny"
	})

	defer os.RemoveAll(dir)
	defer srv.Shutdown()

	codec := rpcClient(t, srv)

	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1")
	waitForLeaderEstablishment(t, srv)

	_, err := upsertTestCustomizedNamespace(codec, masterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooToken, err := upsertTestToken(codec, masterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			structs.ACLTokenPolicyLink{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	nodeName := uniqueNodeName(t.Name())
	nodeID := types.NodeID("9134c3bc-fffa-409a-a29f-09528ceb8220")

	// register a node with the masterToken
	nodeRegistration := structs.RegisterRequest{
		Datacenter:   "dc1",
		ID:           nodeID,
		Node:         nodeName,
		Address:      "127.0.0.1",
		WriteRequest: structs.WriteRequest{Token: masterToken},
	}
	var out struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &nodeRegistration, &out))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	svcRegistered := t.Run("Register", func(t *testing.T) {
		request := structs.RegisterRequest{
			Datacenter:     "dc1",
			ID:             nodeID,
			Node:           nodeName,
			Address:        "127.0.0.1",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Service: "db",
				Port:    8000,
			},
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
		}

		var out struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &request, &out))

		_, services, err := srv.fsm.State().ServiceNodes(nil, "db", &fooMeta)
		require.NoError(t, err)
		require.Len(t, services, 1)
		require.Equal(t, "foo", services[0].Namespace)
	})

	t.Run("ListServices", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.DCSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var out structs.IndexedServices
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.ListServices", &request, &out))
		require.Len(t, out.Services, 1, "Services: %+v", out.Services)
		require.Contains(t, out.Services, "db")
		require.Equal(t, "foo", out.EnterpriseMeta.Namespace)
	})

	t.Run("ServiceNodes", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.ServiceSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			ServiceName:  "db",
		}

		var out structs.IndexedServiceNodes
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.ServiceNodes", &request, &out))
		require.Len(t, out.ServiceNodes, 1)
		require.Equal(t, "foo", out.ServiceNodes[0].Namespace)
	})

	t.Run("NodeServices", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Node:         nodeName,
		}

		var out structs.IndexedNodeServices
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.NodeServices", &request, &out))
		require.NotNil(t, out.NodeServices)
		require.Len(t, out.NodeServices.Services, 1)
		require.Contains(t, out.NodeServices.Services, "db")
		require.Equal(t, "foo", out.NodeServices.Services["db"].Namespace)
	})

	t.Run("NodeServiceList", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Node:         nodeName,
		}

		var out structs.IndexedNodeServiceList
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.NodeServiceList", &request, &out))
		require.NotNil(t, out.NodeServices)
		require.Len(t, out.NodeServices.Services, 1)
		require.Equal(t, "foo", out.NodeServices.Services[0].Namespace)
	})

	t.Run("Deregister", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.DeregisterRequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
			Node:         nodeName,
			ServiceID:    "db",
		}

		var out struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &request, &out))

		_, services, err := srv.fsm.State().ServiceNodes(nil, "db", &fooMeta)
		require.NoError(t, err)
		require.Len(t, services, 0)
	})

}
