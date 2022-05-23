//go:build consulent
// +build consulent

package state

import (
	"fmt"

	"github.com/golang/protobuf/proto"
	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

const (
	tablePartition = "partition"
)

func partitionTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: tablePartition,
		Indexes: map[string]*memdb.IndexSchema{
			indexID: {
				Name:         indexID,
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Name",
					Lowercase: true,
				},
			},
			"deleted": {
				Name:         "deleted",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.ConditionalIndex{
					Conditional: func(obj interface{}) (bool, error) {
						if partition, ok := obj.(*pbpartition.Partition); ok {
							return !partition.IsActive(), nil
						}
						return false, nil
					},
				},
			},
		},
	}
}

func (s *Snapshot) Partitions() (memdb.ResultIterator, error) {
	return s.tx.Get(tablePartition, indexID)
}

func (r *Restore) Partition(ns *pbpartition.Partition) error {
	if err := r.tx.Insert(tablePartition, ns); err != nil {
		return fmt.Errorf("failed restoring partition: %v", err)
	}

	return nil
}

func (s *Store) PartitionWrite(idx uint64, ns *pbpartition.Partition) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := partitionWriteTxn(tx, idx, ns); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) PartitionRead(ws memdb.WatchSet, name string) (uint64, *pbpartition.Partition, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return partitionReadTxn(tx, ws, name)
}

func (s *Store) PartitionList(ws memdb.WatchSet) (uint64, []*pbpartition.Partition, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return partitionListTxn(tx, ws)
}

func (s *Store) PartitionDelete(idx uint64, name string) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := partitionDeleteTxn(tx, idx, name); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) PartitionListDeleted(ws memdb.WatchSet) (uint64, []*pbpartition.Partition, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return partitionListDeletedTxn(tx, ws)
}

func partitionWriteTxn(tx WriteTxn, idx uint64, partition *pbpartition.Partition) error {
	if canWrite, err := canCreatePartitions(tx, nil); err != nil {
		return err
	} else if !canWrite && partition.Name != pbpartition.DefaultName {
		return fmt.Errorf("partitions cannot be manipulated while datacenters are WAN federated")
	}

	existingRaw, err := tx.First(tablePartition, "id", partition.Name)
	if err != nil {
		return fmt.Errorf("failed partition lookup: %v", err)
	}

	existing, ok := existingRaw.(*pbpartition.Partition)
	if existingRaw != nil && !ok {
		return fmt.Errorf("invalid type %T", existingRaw)
	}

	createDefaultNamespace := false
	if existing != nil {
		// prevent modifications to a Partition marked for deletion
		if !existing.IsActive() {
			return fmt.Errorf("cannot write to partition %q that is marked for deletion", existing.Name)
		}

		if !partition.IsActive() {
			_, namespaces, err := namespaceListTxn(tx, nil, partition.Name)
			if err != nil {
				return fmt.Errorf("failed namespace lookup for partition: %v", err)
			}

			// If this partition is being deleted, mark any namespaces within the partition for deletion as well.
			for _, ns := range namespaces {
				if ns.IsActive() {
					deletedNs := proto.Clone(ns).(*pbnamespace.Namespace)
					deletedAt := structs.TimeFromProto(partition.DeletedAt)
					deletedNs.DeletedAt = structs.TimeToProto(deletedAt)
					if err := namespaceWriteTxn(tx, idx, deletedNs, false); err != nil {
						return fmt.Errorf("failed deleting namespace within partition: %v", err)
					}
				}
			}
		}

		partition.CreateIndex = existing.CreateIndex
	} else {
		// cannot create a policy while simultaneously marking for deletion
		if !partition.IsActive() {
			return fmt.Errorf("Cannot create partition that is marked for deletion")
		}

		partition.CreateIndex = idx
		createDefaultNamespace = true
	}

	partition.ModifyIndex = idx

	if err := tx.Insert(tablePartition, partition); err != nil {
		return fmt.Errorf("failed inserting partition: %v", err)
	}
	if err := tx.Insert(tableIndex, &IndexEntry{tablePartition, idx}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	if createDefaultNamespace && partition.Name != pbpartition.DefaultName {
		// If this is creating a new partition, initialize it with the default
		// namespace.
		defaultNs := &pbnamespace.Namespace{
			Name:      pbnamespace.DefaultName,
			Partition: partition.Name,
		}
		if err := namespaceWriteTxn(tx, idx, defaultNs, false); err != nil {
			return fmt.Errorf("failed to create default namespace: %w", err)
		}
	}

	return nil
}

func partitionReadTxn(tx ReadTxn, ws memdb.WatchSet, name string) (uint64, *pbpartition.Partition, error) {
	watchCh, partition, err := tx.FirstWatch(tablePartition, indexID, name)
	if err != nil {
		return 0, nil, fmt.Errorf("failed partition lookup: %v", err)
	}

	existing, ok := partition.(*pbpartition.Partition)
	if partition != nil && !ok {
		return 0, nil, fmt.Errorf("invalid type %T", partition)
	}

	ws.Add(watchCh)
	if partition == nil {
		// Return the tables index and watch it for changes if the partition doesn't exist
		return maxIndexWatchTxn(tx, nil, tablePartition), nil, nil
	}

	return existing.ModifyIndex, existing, nil
}

func partitionListTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbpartition.Partition, error) {
	iter, err := tx.Get(tablePartition, indexID)
	if err != nil {
		return 0, nil, fmt.Errorf("failed partition lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the partition table
	// This is sufficient to pick up any changes to partitions.
	idx := maxIndexWatchTxn(tx, ws, tablePartition)

	var result []*pbpartition.Partition
	for entry := iter.Next(); entry != nil; entry = iter.Next() {
		partition, _ := entry.(*pbpartition.Partition)
		result = append(result, partition)
	}

	return idx, result, nil
}

func partitionDeleteTxn(tx WriteTxn, idx uint64, name string) error {
	existing, err := tx.First(tablePartition, indexID, name)
	if err != nil {
		return fmt.Errorf("failed partition lookup: %v", err)
	}

	if existing == nil {
		return nil
	}

	if existing.(*pbpartition.Partition).IsActive() {
		return fmt.Errorf("Cannot delete a partition without first marking for deletion")
	}

	if err := tx.Delete(tablePartition, existing); err != nil {
		return fmt.Errorf("failed deleting partition: %v", err)
	}
	if err := tx.Insert(tableIndex, &IndexEntry{tablePartition, idx}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	return nil
}

func partitionListDeletedTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbpartition.Partition, error) {
	iter, err := tx.Get(tablePartition, indexDeleted, true)
	if err != nil {
		return 0, nil, fmt.Errorf("failed partition lookup: %v", err)
	}

	ws.Add(iter.WatchCh())

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the partition table
	// This is sufficient to pick up any changes to partition.
	idx := maxIndexTxn(tx, tablePartition)

	var result []*pbpartition.Partition
	for t := iter.Next(); t != nil; t = iter.Next() {
		result = append(result, t.(*pbpartition.Partition))
	}

	return idx, result, nil
}

func (s *Store) CanCreatePartitions(ws memdb.WatchSet) (bool, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()
	return canCreatePartitions(tx, ws)
}

func canCreatePartitions(tx ReadTxn, ws memdb.WatchSet) (bool, error) {
	choice, err := getPartitionOrDatacenterChoice(tx, ws)
	if err != nil {
		return false, err
	}

	switch choice {
	case eitherPartitionsOrDatacentersAllowed, onlyPartitionsAllowed:
		return true, nil
	default:
		return false, nil
	}
}

func (s *Store) CanJoinDatacenters(ws memdb.WatchSet) (bool, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()
	return canJoinDatacenters(tx, ws)
}

func canJoinDatacenters(tx ReadTxn, ws memdb.WatchSet) (bool, error) {
	choice, err := getPartitionOrDatacenterChoice(tx, ws)
	if err != nil {
		return false, err
	}

	switch choice {
	case eitherPartitionsOrDatacentersAllowed, onlyDatacentersAllowed:
		return true, nil
	default:
		return false, nil
	}
}

func getPartitionOrDatacenterChoice(tx ReadTxn, ws memdb.WatchSet) (partitionsOrDatacentersChoice, error) {
	if hasAny, err := hasNonDefaultPartitions(tx, ws); err != nil {
		return eitherPartitionsOrDatacentersAllowed, err
	} else if hasAny {
		return onlyPartitionsAllowed, nil
	}

	if hasAny, err := hasNetworkAreas(tx, ws); err != nil {
		return eitherPartitionsOrDatacentersAllowed, err
	} else if hasAny {
		return onlyDatacentersAllowed, nil
	}

	if hasAny, err := hasSerfDatacenters(tx, ws); err != nil {
		return eitherPartitionsOrDatacentersAllowed, err
	} else if hasAny {
		return onlyDatacentersAllowed, nil
	}

	return eitherPartitionsOrDatacentersAllowed, nil
}

func hasNonDefaultPartitions(tx ReadTxn, ws memdb.WatchSet) (bool, error) {
	iter, err := tx.Get(tablePartition, indexID)
	if err != nil {
		return false, fmt.Errorf("failed partition lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the partition table
	// This is sufficient to pick up any changes to partitions.
	_ = maxIndexWatchTxn(tx, ws, tablePartition)

	// NOTE: this deliberately includes marked-as-deleted partitions, because
	// the background routines need to wrap up the erasure first. Once things
	// are cleaned up then the partition would be fully deleted from memdb.
	for entry := iter.Next(); entry != nil; entry = iter.Next() {
		partition, _ := entry.(*pbpartition.Partition)
		if partition.Name != pbpartition.DefaultName {
			return true, nil
		}
	}
	return false, nil
}

func hasSerfDatacenters(tx ReadTxn, ws memdb.WatchSet) (bool, error) {
	_, entry, err := systemMetadataGetTxn(tx, ws, structs.SystemMetadataHasWANSerfDatacentersKey)
	if err != nil {
		return false, fmt.Errorf("failed system metadatalookup: %s", err)
	}
	if entry == nil {
		return false, nil
	}
	return entry.Value == "1", nil
}

type partitionsOrDatacentersChoice int

const (
	eitherPartitionsOrDatacentersAllowed partitionsOrDatacentersChoice = iota
	onlyDatacentersAllowed
	onlyPartitionsAllowed
)
