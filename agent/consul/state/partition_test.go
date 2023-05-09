//go:build consulent
// +build consulent

package state

import (
	"testing"
	"time"

	memdb "github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
)

func insertTestPartitions(t *testing.T, s *Store) {
	t.Helper()

	// expressly NOT using the PartitionWrite method on the
	// state store to avoid circular dependencies in tests
	// write test requiring the ability to read and a read
	// test requiring the ability to write.
	tx := s.db.WriteTxn(0)
	defer tx.Abort()
	err := tx.Insert(tablePartition, &pbpartition.Partition{
		Name:        "no-acls",
		CreateIndex: 4,
		ModifyIndex: 4,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePartition, &pbpartition.Partition{
		Name:        "foo",
		CreateIndex: 5,
		ModifyIndex: 5,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePartition, &pbpartition.Partition{
		Name:        "bar",
		CreateIndex: 6,
		ModifyIndex: 6,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePartition, &pbpartition.Partition{
		Name:        "deleted",
		DeletedAt:   timestamppb.New(testDeletedAt),
		CreateIndex: 7,
		ModifyIndex: 7,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePartition, &pbpartition.Partition{
		Name:        "with-namespaces",
		CreateIndex: 8,
		ModifyIndex: 8,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "namespace-1",
		CreateIndex: 9,
		ModifyIndex: 9,
		Partition:   "with-namespaces",
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "namespace-2",
		CreateIndex: 10,
		ModifyIndex: 10,
		Partition:   "with-namespaces",
	})
	require.NoError(t, err)

	err = tx.Insert(tableIndex, &IndexEntry{tablePartition, 10})
	require.NoError(t, err)
	tx.Commit()
}

func testPartitionStore(t *testing.T) *Store {
	t.Helper()
	s := NewStateStore(nil)
	insertTestPartitions(t, s)
	return s
}

func TestStateStore_Partition_Read(t *testing.T) {
	t.Run("no-acls", func(t *testing.T) {
		s := testPartitionStore(t)
		idx, partition, err := s.PartitionRead(nil, "no-acls")
		require.NoError(t, err)
		require.Equal(t, uint64(4), idx)
		require.Equal(t, "no-acls", partition.Name)
		require.Equal(t, uint64(4), partition.CreateIndex)
		require.Equal(t, uint64(4), partition.ModifyIndex)
	})
}

func TestStateStore_Partition_Read_Watches(t *testing.T) {
	s := NewStateStore(nil)

	var lastIdx uint64

	// create JUST the default
	lastIdx++
	require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: pbpartition.DefaultName}))

	testutil.RunStep(t, "inserts fire read watch", func(t *testing.T) {
		// set up a watch
		ws := memdb.NewWatchSet()

		idx, partition, err := s.PartitionRead(ws, "foo")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Nil(t, partition)

		// insert partition
		lastIdx++
		require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: "foo"}))

		// Inserts wake up the read
		require.True(t, watchFired(ws))

		idx, partition, err = s.PartitionRead(ws, "foo")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Empty(t, partition.Description)
	})

	testutil.RunStep(t, "updates fire read watch", func(t *testing.T) {
		// set up a watch
		ws := memdb.NewWatchSet()

		idx, partition, err := s.PartitionRead(ws, "foo")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Empty(t, partition.Description)

		// update a partition (and mark it so that the next delete will work)
		lastIdx++
		require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{
			Name:        "foo",
			DeletedAt:   timestamppb.New(testDeletedAt),
			Description: "blah",
		}))

		// Updates wake up the read
		require.True(t, watchFired(ws))

		idx, partition, err = s.PartitionRead(ws, "foo")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Equal(t, "blah", partition.Description)
	})

	testutil.RunStep(t, "deletes fire read watch", func(t *testing.T) {
		// set up a watch
		ws := memdb.NewWatchSet()

		idx, partition, err := s.PartitionRead(ws, "foo")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Equal(t, "blah", partition.Description)

		// insert partition
		lastIdx++
		require.NoError(t, s.PartitionDelete(lastIdx, "foo"))

		// Updates wake up the read
		require.True(t, watchFired(ws))

		idx, partition, err = s.PartitionRead(ws, "foo")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Nil(t, partition)
	})
}

func TestStateStore_Partition_Write(t *testing.T) {
	t.Run("create-deleted", func(t *testing.T) {
		t.Parallel()
		s := testStateStore(t)

		err := s.PartitionWrite(42, &pbpartition.Partition{
			Name:      "deleted",
			DeletedAt: timestamppb.New(testDeletedAt),
		})

		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot create partition that is marked for deletion")
	})

	t.Run("create", func(t *testing.T) {
		s := testStateStore(t)

		err := s.PartitionWrite(42, &pbpartition.Partition{
			Name: "foo",
		})
		require.NoError(t, err)

		idx, partition, err := s.PartitionRead(nil, "foo")
		require.NoError(t, err)
		require.Equal(t, uint64(42), idx)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Equal(t, uint64(42), partition.CreateIndex)
		require.Equal(t, uint64(42), partition.ModifyIndex)
	})

	t.Run("update", func(t *testing.T) {
		s := testStateStore(t)

		err := s.PartitionWrite(42, &pbpartition.Partition{
			Name:        "foo",
			Description: "created",
		})
		require.NoError(t, err)

		// Update the description
		err = s.PartitionWrite(43, &pbpartition.Partition{
			Name:        "foo",
			Description: "updated",
		})
		require.NoError(t, err)

		// Ensure the update took effect and raft indices got updated accordingly
		idx, partition, err := s.PartitionRead(nil, "foo")
		require.NoError(t, err)
		require.Equal(t, uint64(43), idx)
		require.NotNil(t, partition)
		require.Equal(t, "foo", partition.Name)
		require.Equal(t, uint64(42), partition.CreateIndex)
		require.Equal(t, uint64(43), partition.ModifyIndex)
	})
}

func TestStateStore_Partition_List(t *testing.T) {
	s := testPartitionStore(t)

	idx, partitions, err := s.PartitionList(nil)

	require.NoError(t, err)
	require.Equal(t, uint64(10), idx)
	require.Len(t, partitions, 5)

	var partitionNames []string
	for _, partition := range partitions {
		partitionNames = append(partitionNames, partition.Name)
	}

	require.ElementsMatch(t, partitionNames, []string{"no-acls", "foo", "bar", "deleted", "with-namespaces"})
}

func TestStateStore_Partition_ListDeleted(t *testing.T) {
	s := testPartitionStore(t)

	idx, partitions, err := s.PartitionListDeleted(nil)

	require.NoError(t, err)
	require.Equal(t, uint64(10), idx)
	require.Len(t, partitions, 1)

	var partitionNames []string
	for _, partition := range partitions {
		partitionNames = append(partitionNames, partition.Name)
	}

	require.ElementsMatch(t, partitionNames, []string{"deleted"})
}

func TestStateStore_Partition_List_Watches(t *testing.T) {
	testStateStore_Partition_List_Watches(t, (*Store).PartitionList, false)
}
func TestStateStore_Partition_ListDeleted_Watches(t *testing.T) {
	testStateStore_Partition_List_Watches(t, (*Store).PartitionListDeleted, true)
}
func testStateStore_Partition_List_Watches(
	t *testing.T,
	partitionListFn func(s *Store, ws memdb.WatchSet) (uint64, []*pbpartition.Partition, error),
	deletedOnly bool,
) {
	s := NewStateStore(nil)

	var lastIdx uint64

	// create JUST the default
	lastIdx++
	require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: pbpartition.DefaultName}))

	testutil.RunStep(t, "inserts fire list watch", func(t *testing.T) {
		// set up a watch
		ws := memdb.NewWatchSet()

		idx, partitions, err := partitionListFn(s, ws)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		if deletedOnly {
			require.Len(t, partitions, 0)
		} else {
			require.Len(t, partitions, 1)
		}

		// insert partition
		lastIdx++
		require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: "foo"}))

		// Inserts wake up the list
		require.True(t, watchFired(ws))

		idx, partitions, err = partitionListFn(s, ws)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		if deletedOnly {
			require.Len(t, partitions, 0)
		} else {
			require.Len(t, partitions, 2)
		}
	})

	testutil.RunStep(t, "updates fire list watch", func(t *testing.T) {
		// set up a watch
		ws := memdb.NewWatchSet()

		idx, partitions, err := partitionListFn(s, ws)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		if deletedOnly {
			require.Len(t, partitions, 0)
		} else {
			require.Len(t, partitions, 2)
		}

		// update a partition (and mark it so that the next delete will work)
		lastIdx++
		require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{
			Name:        "foo",
			DeletedAt:   timestamppb.New(testDeletedAt),
			Description: "blah",
		}))

		// Updates wake up the list
		require.True(t, watchFired(ws))

		idx, partitions, err = partitionListFn(s, ws)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		if deletedOnly {
			require.Len(t, partitions, 1)
		} else {
			require.Len(t, partitions, 2)
		}
	})

	testutil.RunStep(t, "deletes fire list watch", func(t *testing.T) {
		// set up a watch
		ws := memdb.NewWatchSet()

		idx, partitions, err := partitionListFn(s, ws)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		if deletedOnly {
			require.Len(t, partitions, 1)
		} else {
			require.Len(t, partitions, 2)
		}

		// delete partition
		lastIdx++
		require.NoError(t, s.PartitionDelete(lastIdx, "foo"))

		// Inserts wake up the list
		require.True(t, watchFired(ws))

		idx, partitions, err = partitionListFn(s, nil)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		if deletedOnly {
			require.Len(t, partitions, 0)
		} else {
			require.Len(t, partitions, 1)
		}
	})
}

func TestStateStore_Partition_Delete(t *testing.T) {
	t.Run("delete-without-marking", func(t *testing.T) {
		s := testPartitionStore(t)

		err := s.PartitionDelete(9, "no-acls")
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot delete a partition without first marking for deletion")
	})

	t.Run("delete-marked", func(t *testing.T) {
		s := testPartitionStore(t)

		err := s.PartitionDelete(9, "deleted")
		require.NoError(t, err)

		_, partition, err := s.PartitionRead(nil, "deleted")
		require.NoError(t, err)
		require.Nil(t, partition)
	})

	t.Run("mark-namespaces-deleted", func(t *testing.T) {
		s := testPartitionStore(t)

		deletedAt := time.Now().UTC()
		err := s.PartitionWrite(9, &pbpartition.Partition{
			Name:        "with-namespaces",
			DeletedAt:   timestamppb.New(deletedAt),
			CreateIndex: 42,
			ModifyIndex: 42,
		})
		require.NoError(t, err)

		_, namespaces, err := s.NamespaceList(nil, "with-namespaces")
		require.NoError(t, err)
		require.Len(t, namespaces, 2)
		for _, ns := range namespaces {
			require.Equal(t, ns.DeletedAt, timestamppb.New(deletedAt.UTC()))
		}
	})
}
