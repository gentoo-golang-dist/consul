// +build consulent

package consul

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"
)

func TestCoordinate_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	_, srv, codec := testACLServerWithConfig(t, func(c *Config) {
		c.CoordinateUpdatePeriod = 500 * time.Millisecond
		c.CoordinateUpdateBatchSize = 5
		c.CoordinateUpdateMaxBatches = 2
	}, false)
	waitForLeaderEstablishment(t, srv)

	// Register some nodes.
	require.NoError(t, upsertTestNode(codec, TestDefaultMasterToken, "dc1", "node1", nil))
	err := upsertTestNamespace(codec, TestDefaultMasterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	// Send an update for the first node - it should fail due to ACLs
	arg1 := structs.CoordinateUpdateRequest{
		Datacenter:   "dc1",
		Node:         "node1",
		Coord:        generateRandomCoordinate(),
		WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
	}
	var out struct{}
	err = msgpackrpc.CallWithCodec(codec, "Coordinate.Update", &arg1, &out)
	requirePermissionDeniedError(t, err)

	// Send an update for the node with the master token - this will be allowed.
	arg2 := structs.CoordinateUpdateRequest{
		Datacenter:   "dc1",
		Node:         "node1",
		Coord:        generateRandomCoordinate(),
		WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
	}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Coordinate.Update", &arg2, &out))

	req := structs.NodeSpecificRequest{
		Datacenter:   "dc1",
		Node:         "node1",
		QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
	}

	var coords structs.IndexedCoordinates
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Coordinate.Node", &req, &coords), "Could not read coordinate with namespace-management token")

}
