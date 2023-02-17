//go:build consulent
// +build consulent

package consul

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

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

	// inject a new partition
	partitionClient := testPartitionClient(t, s1)
	_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{Name: "part1"},
	})
	require.NoError(t, err)

	// Wait to make sure the syncer adds it to the gossip partition map.
	retry.Run(t, func(r *retry.R) {
		if _, ok := s1.gossipPartitions.GetSerfPartition("part1"); !ok {
			r.Fatalf("no cluster")
		}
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
		cluster, ok := s1.gossipPartitions.GetSerfPartition("part1")
		if !ok {
			r.Fatal("no cluster")
		}
		if got, want := len(cluster.Members()), 2; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})

	// Delete the partition.
	_, err = partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
		Name: "part1",
	})
	require.NoError(t, err)

	// Wait to make sure the syncer removes it from the gossip partition map.
	retry.Run(t, func(r *retry.R) {
		if _, ok := s1.gossipPartitions.GetSerfPartition("part1"); ok {
			r.Fatal("still has a cluster")
		}
	})

	// Make sure there's no snapshot left behind.
	path := s1.serfPartitionSnapshotPath("part1")
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		t.Fatalf("bad: %v", err)
	}
}
