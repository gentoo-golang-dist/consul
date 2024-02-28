//go:build consulent

package consul

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/serf/serf"
)

func requirePartitionGossip(t testutil.TestingTB, s *Server, name string) *serf.Serf {
	cluster, ok := s.gossipPartitions.GetSerfPartition(name)
	require.True(t, ok, "no cluster")
	return cluster
}

func requirePartitionNoGossip(t testutil.TestingTB, s *Server, name string) {
	_, ok := s.gossipPartitions.GetSerfPartition(name)
	require.False(t, ok, "should not have cluster")
}

func TestPartitionGossipSyncer_syncGossip(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	waitForLeaderEstablishment(t, s1)

	partitionClient := testPartitionClient(t, s1)

	// inject a new partition with gossip syncing disabled
	_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:          "part1",
			DisableGossip: true,
		},
	})
	require.NoError(t, err)

	// Attempting to

	// inject a new partition
	_, err = partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{Name: "part2"},
	})
	require.NoError(t, err)

	// Wait to make sure the syncer adds it to the gossip partition map.
	retry.Run(t, func(r *retry.R) {
		requirePartitionGossip(r, s1, "part2")
		requirePartitionNoGossip(r, s1, "part1")
	})

	// Fire up a second local server and make sure it flood joins.
	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Bootstrap = false
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()
	joinLAN(t, s2, s1)

	waitForLeaderEstablishment(t, s1, s2)

	// Wait to see two members in the non-default partition.
	retry.Run(t, func(r *retry.R) {
		cluster := requirePartitionGossip(r, s1, "part2")
		require.Len(r, cluster.Members(), 2, "expected 2 members")
	})

	// enable gossip for a partition that previously had it disabled.
	_, err = partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:          "part1",
			DisableGossip: false,
		},
	})
	require.NoError(t, err)

	// Wait until gossip starts syncing for the updated partition
	retry.Run(t, func(r *retry.R) {
		requirePartitionGossip(r, s1, "part1")
	})

	// disable gossip syncing for the partition again
	_, err = partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:          "part1",
			DisableGossip: true,
		},
	})
	require.NoError(t, err)

	// Wait until gossip is stopped for the updated partition
	retry.Run(t, func(r *retry.R) {
		requirePartitionNoGossip(r, s1, "part1")
		require.NoFileExists(r, s1.serfPartitionSnapshotPath("part1"))
	})

	// Delete the partition.
	_, err = partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
		Name: "part2",
	})
	require.NoError(t, err)

	// Wait to make sure the syncer removes it from the gossip partition map.
	retry.Run(t, func(r *retry.R) {
		requirePartitionNoGossip(r, s1, "part2")
		// Make sure there's no snapshot left behind.
		require.NoFileExists(r, s1.serfPartitionSnapshotPath("part2"))
	})
}
