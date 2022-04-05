//go:build consulent
// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
)

// This is a beast of a test, but the setup is so extensive it makes sense to
// walk through the different cases once we have it up. This is broken into
// sections so it's still pretty easy to read.
func TestPreparedQuery_Enterprise_Execute(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	dir, srv := testServerWithConfig(t)
	defer os.RemoveAll(dir)
	defer srv.Shutdown()
	codec := rpcClient(t, srv)
	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1")

	err := upsertTestNamespace(codec, "", "dc1", "foo", nil)
	require.NoError(t, err)
	err = upsertTestNamespace(codec, "", "dc1", "bar", nil)
	require.NoError(t, err)

	// register the web service in ns foo
	registration := &structs.RegisterRequest{
		Datacenter: "dc1",
		Node:       "node1",
		Address:    "198.18.0.1",
		Service: &structs.NodeService{
			Service:        "web",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
	}
	var registrationReply struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", registration, &registrationReply))

	// register the web service in ns bar
	registration = &structs.RegisterRequest{
		Datacenter: "dc1",
		Node:       "node2",
		Address:    "198.18.0.2",
		Service: &structs.NodeService{
			Service:        "web",
			Port:           80,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", registration, &registrationReply))

	// Set up a service query.
	query := structs.PreparedQueryRequest{
		Datacenter: "dc1",
		Op:         structs.PreparedQueryCreate,
		Query: &structs.PreparedQuery{
			Name: "test",
			Service: structs.ServiceQuery{
				Service:        "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			DNS: structs.QueryDNSOptions{
				TTL: "10s",
			},
		},
	}

	require.NoError(t, msgpackrpc.CallWithCodec(codec, "PreparedQuery.Apply", &query, &query.Query.ID))

	req := structs.PreparedQueryExecuteRequest{
		Datacenter:    "dc1",
		QueryIDOrName: query.Query.ID,
	}

	var reply structs.PreparedQueryExecuteResponse
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "PreparedQuery.Execute", &req, &reply))
	require.Len(t, reply.Nodes, 1)
	require.Equal(t, "web", reply.Service)
	require.Equal(t, "foo", reply.EnterpriseMeta.Namespace)
	require.Equal(t, "web", reply.Nodes[0].Service.Service)
	require.Equal(t, "foo", reply.Nodes[0].Service.EnterpriseMeta.Namespace)
	require.Equal(t, "198.18.0.1", reply.Nodes[0].Node.Address)
}
