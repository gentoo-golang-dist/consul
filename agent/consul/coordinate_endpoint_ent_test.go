//go:build consulent
// +build consulent

package consul

import (
	"testing"
	"time"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
)

func TestCoordinate_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, func(c *Config) {
		c.CoordinateUpdatePeriod = 500 * time.Millisecond
		c.CoordinateUpdateBatchSize = 5
		c.CoordinateUpdateMaxBatches = 2
	}, false)
	waitForLeaderEstablishment(t, srv)

	// insert east, west partitions
	insertTestPartitions(t, srv)

	// Need to sync state with gossip for Coordinate.Update to work.
	err := srv.syncGossipPartitions(nil, srv.fsm.State())
	require.NoError(t, err)

	// Register some nodes.
	require.NoError(t, upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", "node1", "default", nil))
	require.NoError(t, upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", "node-east", "east", nil))
	require.NoError(t, upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", "node-west", "west", nil))

	makeToken := func(t *testing.T, policy string) string {
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		return token.SecretID
	}

	// END SETUP

	type testcase struct {
		name       string
		targetNode string
		partition  string
		token      string
		deny       bool
	}
	run := func(t *testing.T, tc testcase) {
		req := structs.CoordinateUpdateRequest{
			Datacenter:   "dc1",
			Node:         tc.targetNode,
			Coord:        generateRandomCoordinate(),
			WriteRequest: structs.WriteRequest{Token: tc.token},
		}
		if tc.partition != "" {
			req.Partition = tc.partition
		}
		var out struct{}
		err := msgpackrpc.CallWithCodec(codec, "Coordinate.Update", &req, &out)
		if tc.deny {
			requirePermissionDeniedError(t, err)
			return
		}
		require.NoError(t, err)

		req2 := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			Node:         tc.targetNode,
			QueryOptions: structs.QueryOptions{Token: tc.token},
		}
		if tc.partition != "" {
			req2.Partition = tc.partition
		}
		var coords structs.IndexedCoordinates
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Coordinate.Node", &req2, &coords), "Could not read updated coordinate")

	}
	tcs := []testcase{
		{
			name:       "initial management token succeeds",
			targetNode: "node1",
			token:      TestDefaultInitialManagementToken,
			deny:       false,
		},
		{
			name:       "read token fails",
			targetNode: "node1",
			token:      makeToken(t, `node "node1" { policy = "read" }`),
			deny:       true,
		},
		{
			name:       "write token succeeds",
			targetNode: "node1",
			token:      makeToken(t, `node "node1" { policy = "write" }`),
			deny:       false,
		},
		{
			name:       "node-east write token in default partition fails",
			targetNode: "node-east",
			partition:  "east",
			token:      makeToken(t, `node "node-east" { policy = "write" }`), // should fail due to lack of partition
			deny:       true,
		},
		{
			name:       "node-east write token in east partition succeeds",
			targetNode: "node-east",
			partition:  "east",
			token:      makeToken(t, `partition "east" { node "node-east" { policy = "write" } }`),
			deny:       false,
		},
		{
			name:       "cannot use different partition token",
			targetNode: "node-east",
			partition:  "east",
			token:      makeToken(t, `partition "west" { node_prefix "" { policy = "write" } }`),
			deny:       true,
		},
		{
			name:       "partition_prefix works",
			targetNode: "node-east",
			partition:  "east",
			token:      makeToken(t, `partition_prefix "" { node_prefix "" { policy = "write" } }`),
			deny:       false,
		},
		{
			name:       "node-east doesn't exist but ACL passes",
			targetNode: "node-east",
			partition:  "west",
			token:      makeToken(t, `partition "west" { node_prefix "" { policy = "write" } }`),
			deny:       false,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
