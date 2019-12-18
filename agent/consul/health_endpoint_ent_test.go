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

func TestHealth_Enterprise_InferNamespace(t *testing.T) {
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

	// all the ent meta in the service and check will be inferred here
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
		Check: &structs.HealthCheck{
			Node:        nodeName,
			CheckID:     "db:ttl",
			Name:        "db:ttl",
			Status:      "passing",
			ServiceID:   "db",
			ServiceName: "db",
			Type:        "ttl",
		},
		WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
	}

	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &request, &out))

	t.Run("ChecksInState", func(t *testing.T) {
		request := structs.ChecksInStateRequest{
			Datacenter:   "dc1",
			State:        "any",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var out structs.IndexedHealthChecks
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ChecksInState", &request, &out))
		require.Len(t, out.HealthChecks, 1, "HealthChecks: %+v", out.HealthChecks)
		require.Equal(t, "db:ttl", out.HealthChecks[0].Name)
		require.Equal(t, "foo", out.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("NodeChecks", func(t *testing.T) {
		request := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Node:         nodeName,
		}

		var out structs.IndexedHealthChecks
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.NodeChecks", &request, &out))
		require.Len(t, out.HealthChecks, 1, "HealthChecks: %+v", out.HealthChecks)
		require.Equal(t, "db:ttl", out.HealthChecks[0].Name)
		require.Equal(t, "foo", out.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("ServiceChecks", func(t *testing.T) {
		request := structs.ServiceSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			ServiceName:  "db",
		}

		var out structs.IndexedHealthChecks
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ServiceChecks", &request, &out))
		require.Len(t, out.HealthChecks, 1, "HealthChecks: %+v", out.HealthChecks)
		require.Equal(t, "db:ttl", out.HealthChecks[0].Name)
		require.Equal(t, "foo", out.HealthChecks[0].EnterpriseMeta.Namespace)
	})

	t.Run("ServiceNodes", func(t *testing.T) {
		request := structs.ServiceSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			ServiceName:  "db",
		}

		var out structs.IndexedCheckServiceNodes
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Health.ServiceNodes", &request, &out))
		require.Len(t, out.Nodes, 1)
		require.Equal(t, "db", out.Nodes[0].Service.Service)
		require.Equal(t, "foo", out.Nodes[0].Service.Namespace)
	})

}
