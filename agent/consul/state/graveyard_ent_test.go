//go:build consulent
// +build consulent

package state

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func TestGraveyard_Lifecycle_Namespaced(t *testing.T) {
	t.Parallel()

	g := NewGraveyard(nil)

	// Make a donor state store to steal its database, all prepared for
	// tombstones.
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Create some tombstones.
	func() {
		tx := s.db.WriteTxn(0)
		defer tx.Abort()

		if err := g.InsertTxn(tx, "foo/in/the/house", 2, &fooMeta); err != nil {
			t.Fatalf("err: %s", err)
		}
		// Should use default namespace when none is provided
		if err := g.InsertTxn(tx, "foo/bar/baz", 5, nil); err != nil {
			t.Fatalf("err: %s", err)
		}
		if err := g.InsertTxn(tx, "foo/bar/zoo", 8, nil); err != nil {
			t.Fatalf("err: %s", err)
		}
		require.NoError(t, tx.Commit())
	}()

	// Check some prefixes.
	func() {
		tx := s.db.Txn(false)
		defer tx.Abort()

		if idx, err := g.GetMaxIndexTxn(tx, "foo", &fooMeta); idx != 2 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo", nil); idx != 8 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo/in/the/house", &fooMeta); idx != 2 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo/bar/baz", nil); idx != 5 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo/bar/zoo", nil); idx != 8 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "", &acl.EnterpriseMeta{Namespace: "*"}); idx != 8 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "nope", &acl.EnterpriseMeta{Namespace: "*"}); idx != 0 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
	}()

	// Reap some tombstones.
	func() {
		tx := s.db.WriteTxn(6)
		defer tx.Abort()

		// Reaping tombstones is not NS aware. Reaping is done by the leader to manage garbage collection of tombstones.
		// This is done by the leader and does not need to be restricted to specific namespaces.
		if err := g.ReapTxn(tx, 6); err != nil {
			t.Fatalf("err: %s", err)
		}
		require.NoError(t, tx.Commit())
	}()

	// Check prefixes to see that the reap took effect at the right index.
	func() {
		tx := s.db.Txn(false)
		defer tx.Abort()

		if idx, err := g.GetMaxIndexTxn(tx, "foo", nil); idx != 8 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo", &fooMeta); idx != 0 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo/in/the/house", &fooMeta); idx != 0 || err != nil {
			// Idx was 2, and we reaped at 6
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo/bar/baz", nil); idx != 0 || err != nil {
			// Idx was 5, and we reaped at 6
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "foo/bar/zoo", nil); idx != 8 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "", &acl.EnterpriseMeta{Namespace: "*"}); idx != 8 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
		if idx, err := g.GetMaxIndexTxn(tx, "nope", &acl.EnterpriseMeta{Namespace: "*"}); idx != 0 || err != nil {
			t.Fatalf("bad index: %d (err: %v)", idx, err)
		}
	}()
}

func TestGraveyard_GC_Trigger_Namespaced(t *testing.T) {
	// Set up a fast-expiring GC.
	ttl, granularity := 100*time.Millisecond, 20*time.Millisecond
	gc, err := NewTombstoneGC(ttl, granularity)
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	// Make a new graveyard and assign the GC.
	g := NewGraveyard(gc)
	gc.SetEnabled(true)

	// Make sure there's nothing already expiring.
	if gc.PendingExpiration() {
		t.Fatalf("should not have any expiring items")
	}

	// Create a tombstone but abort the transaction, this should not trigger
	// GC.
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	func() {
		tx := s.db.WriteTxn(2)
		defer tx.Abort()

		if err := g.InsertTxn(tx, "foo/bar", 2, &fooMeta); err != nil {
			t.Fatalf("err: %s", err)
		}
	}()

	// Make sure there's nothing already expiring.
	if gc.PendingExpiration() {
		t.Fatalf("should not have any expiring items")
	}

	// Now commit.
	func() {
		tx := s.db.WriteTxn(2)
		defer tx.Abort()

		if err := g.InsertTxn(tx, "foo/bar", 2, &fooMeta); err != nil {
			t.Fatalf("err: %s", err)
		}
		require.NoError(t, tx.Commit())
	}()

	// Make sure the GC got hinted.
	if !gc.PendingExpiration() {
		t.Fatalf("should have a pending expiration")
	}

	// Make sure the index looks good.
	select {
	case idx := <-gc.ExpireCh():
		if idx != 2 {
			t.Fatalf("bad index: %d", idx)
		}
	case <-time.After(2 * ttl):
		t.Fatalf("should have gotten an expire notice")
	}
}

func TestGraveyard_Snapshot_Restore_Namespaced(t *testing.T) {
	t.Parallel()

	g := NewGraveyard(nil)

	// Make a donor state store to steal its database, all prepared for
	// tombstones.
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	fooMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: pbpartition.DefaultName}

	// Create some tombstones.
	func() {
		tx := s.db.WriteTxn(2)
		defer tx.Abort()

		if err := g.InsertTxn(tx, "foo/in/the/house", 2, &fooMeta); err != nil {
			t.Fatalf("err: %s", err)
		}
		if err := g.InsertTxn(tx, "foo/bar/baz", 5, nil); err != nil {
			t.Fatalf("err: %s", err)
		}
		if err := g.InsertTxn(tx, "foo/bar/baz", 8, &fooMeta); err != nil {
			t.Fatalf("err: %s", err)
		}
		if err := g.InsertTxn(tx, "some/other/path", 9, nil); err != nil {
			t.Fatalf("err: %s", err)
		}
		require.NoError(t, tx.Commit())
	}()

	// Verify the index was set correctly.
	if idx := s.maxIndex(partitionedIndexEntryName(tableTombstones, "default")); idx != 9 {
		t.Fatalf("bad index: %d, expected: 9", idx)
	}

	// Dump them as if we are doing a snapshot.
	dump := func() []*Tombstone {
		tx := s.db.Txn(false)
		defer tx.Abort()

		iter, err := g.DumpTxn(tx)
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		var dump []*Tombstone
		for ti := iter.Next(); ti != nil; ti = iter.Next() {
			dump = append(dump, ti.(*Tombstone))
		}
		return dump
	}()

	// Verify the dump, which should be ordered by key.
	expected := []*Tombstone{
		{Key: "foo/bar/baz", Index: 5, EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition()},
		{Key: "some/other/path", Index: 9, EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition()},
		{Key: "foo/bar/baz", Index: 8, EnterpriseMeta: fooMeta},
		{Key: "foo/in/the/house", Index: 2, EnterpriseMeta: fooMeta},
	}
	require.Equal(t, expected, dump)

	// Make another state store and restore from the dump.
	func() {
		s := testStateStore(t)
		func() {
			tx := s.db.WriteTxn(0)
			defer tx.Abort()

			for _, stone := range dump {
				if err := g.RestoreTxn(tx, stone); err != nil {
					t.Fatalf("err: %s", err)
				}
			}
			require.NoError(t, tx.Commit())
		}()

		// Verify that the restore works.
		if idx := s.maxIndex(partitionedIndexEntryName(tableTombstones, "default")); idx != 9 {
			t.Fatalf("bad index: %d, expected: 9", idx)
		}

		dump := func() []*Tombstone {
			tx := s.db.Txn(false)
			defer tx.Abort()

			iter, err := g.DumpTxn(tx)
			if err != nil {
				t.Fatalf("err: %s", err)
			}
			var dump []*Tombstone
			for ti := iter.Next(); ti != nil; ti = iter.Next() {
				dump = append(dump, ti.(*Tombstone))
			}
			return dump
		}()
		require.Equal(t, expected, dump)
	}()
}
