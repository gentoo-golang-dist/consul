//go:build consulent
// +build consulent

package consul

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"

	memdb "github.com/hashicorp/go-memdb"
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
)

// syncLoopGossipPartitions is a long-running goroutine that is responsible for watching
// changes to the partitions in the state store and applying them to this server's
// gossip multiplexed transport.
func (s *Server) syncLoopGossipPartitions(ctx context.Context) {
	retryLoopBackoff(ctx, func() error {
		return s.syncGossipPartitionsAndBlock(ctx)
	}, func(err error) {
		s.logger.Error("gossip partition sync error (will retry)", "error", err)
	})
}

// syncGossipPartitionsAndBlock syncs the current state store partitions with
// the gossip network and then blocks for changes to the state store.
func (s *Server) syncGossipPartitionsAndBlock(ctx context.Context) (xe error) {
	// Pull the state store contents and set up to block for changes.
	state := s.fsm.State()
	ws := memdb.NewWatchSet()
	ws.Add(state.AbandonCh())
	ws.Add(s.shutdownCh)

	err := s.syncGossipPartitions(ws, state)
	if err != nil {
		return err
	}

	// Block for any changes to the state store.
	ws.WatchCtx(ctx)
	return nil
}

// syncGossipPartitionsAndBlock syncs the current state store partitions with
// the gossip network.
// WARNING: This function is intended to be directly called in tests only and
// must be concurrency safe. In production, syncLoopGossipPartitions will be
// the sole caller of this function.
func (s *Server) syncGossipPartitions(ws memdb.WatchSet, state *state.Store) (xe error) {
	// NOTE: we don't have to use ListKnownPartitionsWithDefault here because
	// the default gossip partition is pre-created and doesn't rely upon the
	// syncer, so it's ok if this function returns nothing.
	_, partitions, err := state.PartitionList(ws)
	if err != nil {
		return err
	}

	// Index all the partitions to make it easier to find partitions to delete.
	index := make(map[string]struct{})
	for _, partition := range partitions {
		index[partition.Name] = struct{}{}
	}

	// Remove any partitions that are no longer present in the state store.
	for _, name := range s.gossipPartitions.ListSerfPartitions() {
		if name == pbpartition.DefaultName {
			continue // does not get removed
		}
		if _, ok := index[name]; ok {
			continue
		}
		cluster, ok := s.gossipPartitions.GetSerfPartition(name)
		if !ok {
			continue
		}
		if err := cluster.Leave(); err != nil {
			s.logger.Warn("Could not leave serf partition", "partition", name, "error", err)
		}
		if err := s.gossipPartitions.RemoveSerfPartition(name); err != nil {
			return err
		}
		if !s.config.DevMode {
			path := s.serfPartitionSnapshotPath(name)
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				s.logger.Warn("Could not remove snapshot for serf partition",
					"snapshot", path,
					"partition", name,
					"error", err,
				)
			}
		}
		s.logger.Debug("Removed serf partition from gossip mux", "partition", name)
	}

	// Add any partitions that are in the state store but not the gossip
	// network, or update existing partitions.
	for _, partition := range partitions {
		name := partition.Name
		if name == pbpartition.DefaultName {
			continue // already exists
		}
		if _, ok := s.gossipPartitions.GetSerfPartition(name); ok {
			continue
		}

		config := CloneSerfLANConfig(s.config.SerfLANConfig)

		cluster, err := s.gossipPartitions.AddSerfPartition(config, name, s.setupPartitionedSerf)
		if err != nil {
			return err
		}

		go s.Flood(addrWithSerfLANPort, cluster)

		s.logger.Debug("Added serf partition to gossip network", "partition", name)
	}
	return nil
}

func (s *Server) setupPartitionedSerf(config *serf.Config, partition string) (*serf.Serf, error) {
	var snapshotPath string
	if structs.IsDefaultPartition(partition) {
		snapshotPath = serfLANSnapshot
	} else {
		snapshotPath = fmt.Sprintf(serfLANPartitionSnapshot, partition)
	}

	cluster, _, err := s.setupSerf(setupSerfOptions{
		Config:       config,
		EventCh:      s.eventChLAN,
		SnapshotPath: snapshotPath,
		Listener:     s.Listener,
		WAN:          false,
		Segment:      "",
		Partition:    partition,
	})
	return cluster, err
}

// serfPartitionSnapshotPath returns the location of the given partition's snapshot.
func (s *Server) serfPartitionSnapshotPath(partition string) string {
	return filepath.Join(s.config.DataDir, "serf", "partition", partition)
}

func addrWithSerfLANPort(md *metadata.Server) (string, error) {
	addr, _, err := net.SplitHostPort(md.Addr.String())
	if err != nil {
		return "", err
	}

	return net.JoinHostPort(addr, strconv.Itoa(md.LanJoinPort)), nil
}
