//go:build consulent
// +build consulent

package state

import (
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/assert"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func testIndexerTableKVs() map[string]indexerTestCase {
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: Query{
					Value:          "TheKey",
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1", Partition: "Ap1"},
				},
				expected: []byte("ap1\x00ns1\x00TheKey\x00"),
			},
			write: indexValue{
				source: &structs.DirEntry{
					Key:            "TheKey",
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1", Partition: "Ap1"},
				},
				expected: []byte("ap1\u0000ns1\x00TheKey\x00"),
			},
			prefix: []indexValue{
				{
					source:   "indexString",
					expected: []byte("indexString"),
				},
				{
					source: Query{
						Value:          "TheKey",
						EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1"},
					},
					expected: []byte("default\u0000ns1\x00TheKey"),
				},
			},
		},
	}
}

func testIndexerTableTombstones() map[string]indexerTestCase {
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: Query{
					Value:          "TheKey",
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1", Partition: "Ap2"},
				},
				expected: []byte("ap2\u0000ns1\x00TheKey\x00"),
			},
			write: indexValue{
				source: &Tombstone{
					Key:            "TheKey",
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1", Partition: "Ap1"},
				},
				expected: []byte("ap1\u0000ns1\x00TheKey\x00"),
			},
			prefix: []indexValue{
				{
					source:   "indexString",
					expected: []byte("indexString"),
				},
				{
					source: Query{
						Value:          "TheKey",
						EnterpriseMeta: structs.EnterpriseMeta{Namespace: "Ns1", Partition: "Ap3"},
					},
					expected: []byte("ap3\u0000ns1\x00TheKey"),
				},
			},
		},
	}
}

func TestStateStore_GC_Namespaced(t *testing.T) {
	// Build up a fast GC.
	ttl := 10 * time.Millisecond
	gran := 5 * time.Millisecond
	gc, err := NewTombstoneGC(ttl, gran)
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Enable it and attach it to the state store.
	gc.SetEnabled(true)
	s := NewStateStore(gc)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create some KV pairs that are duplicated across two namespaces
	// The index that comes back should never be the one for a key in a different namespace
	testSetKey(t, s, 1, "foo/bar", "bar", &fooMeta)
	testSetKey(t, s, 2, "foo/bar", "bar", nil)

	testSetKey(t, s, 3, "foo/baz", "bar", &fooMeta)
	testSetKey(t, s, 4, "foo/baz", "bar", nil)

	testSetKey(t, s, 5, "foo/moo", "bar", &fooMeta)
	testSetKey(t, s, 6, "foo/moo", "bar", nil)

	// Delete a key and make sure the GC sees it.
	if err := s.KVSDelete(7, "foo/bar", nil); err != nil {
		t.Fatalf("err: %s", err)
	}
	select {
	case idx := <-gc.ExpireCh():
		if idx != 7 {
			t.Fatalf("bad index: %d", idx)
		}
	case <-time.After(2 * ttl):
		t.Fatalf("GC never fired")
	}

	// Check for the same behavior with a tree delete.
	if err := s.KVSDeleteTree(7, "foo/baz", nil); err != nil {
		t.Fatalf("err: %s", err)
	}
	select {
	case idx := <-gc.ExpireCh():
		if idx != 7 {
			t.Fatalf("bad index: %d", idx)
		}
	case <-time.After(2 * ttl):
		t.Fatalf("GC never fired")
	}

	// Check for the same behavior with a CAS delete.
	if ok, err := s.KVSDeleteCAS(8, 6, "foo/moo", nil); !ok || err != nil {
		t.Fatalf("err: %v", err)
	}
	select {
	case idx := <-gc.ExpireCh():
		if idx != 8 {
			t.Fatalf("bad index: %d", idx)
		}
	case <-time.After(2 * ttl):
		t.Fatalf("GC never fired")
	}
}

func TestStateStore_KVSSet_KVSGet_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Get on an nonexistent key returns nil.
	ws := memdb.NewWatchSet()
	idx, result, err := s.KVSGet(ws, "foo", nil)
	if result != nil || err != nil || idx != 0 {
		t.Fatalf("expected (0, nil, nil), got : (%#v, %#v, %#v)", idx, result, err)
	}

	// Write a new K/V entry to the store.
	entry := &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("bar"),
		EnterpriseMeta: fooMeta,
	}
	if err := s.KVSSet(1, entry); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	// Writing to a non-existent namespace returns an error
	entry.Namespace = "dne"
	err = s.KVSSet(1, entry)
	if err == nil && !strings.Contains(err.Error(), "does not exist") {
		t.Fatal("expected err inserting into ns that doesn't exist")
	}

	// Get on a nonexistent namespace returns nil
	idx, result, err = s.KVSGet(nil, "foo", &structs.EnterpriseMeta{Namespace: "dne"})
	if result != nil || err != nil || idx != 0 {
		t.Fatalf("expected (0, nil, nil), got : (%#v, %#v, %#v)", idx, result, err)
	}

	// Get to the wrong namespace returns nil
	_, result, err = s.KVSGet(nil, "foo", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result != nil {
		t.Fatalf("expected nil, got %+v", result)
	}

	// Retrieve the K/V entry again.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result == nil {
		t.Fatalf("expected k/v pair, got nothing")
	}
	if idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}

	// Check that the index was injected into the result.
	if result.CreateIndex != 1 || result.ModifyIndex != 1 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}

	// Check that the value matches.
	if v := string(result.Value); v != "bar" {
		t.Fatalf("expected 'bar', got: '%s'", v)
	}

	// Updating the entry works and changes the index.
	update := &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("baz"),
		EnterpriseMeta: fooMeta,
	}
	if err := s.KVSSet(2, update); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	// Fetch the kv pair and check.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 1 || result.ModifyIndex != 2 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "baz" {
		t.Fatalf("expected 'baz', got '%s'", v)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	testRegisterNode(t, s, 3, "node1")
	defaultSession := testUUID()
	if err := s.SessionCreate(4, &structs.Session{
		ID:             defaultSession,
		Node:           "node1",
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	}); err != nil {
		t.Fatalf("err: %s", err)
	}
	update = &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("locked"),
		Session:        defaultSession,
		EnterpriseMeta: fooMeta,
	}
	ok, err := s.KVSLock(6, update)
	if ok || err == nil || !strings.Contains(err.Error(), "invalid session") {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}
	if watchFired(ws) {
		t.Fatalf("watch should not have fired")
	}

	// Make a real session and then lock the key to set the session.
	session := testUUID()
	if err := s.SessionCreate(7, &structs.Session{ID: session, Node: "node1", EnterpriseMeta: fooMeta}); err != nil {
		t.Fatalf("err: %s", err)
	}
	update = &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("locked"),
		Session:        session,
		EnterpriseMeta: fooMeta,
	}
	ok, err = s.KVSLock(8, update)
	if !ok || err != nil {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Fetch the kv pair and check.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 1 || result.ModifyIndex != 8 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "locked" {
		t.Fatalf("expected 'zoo', got '%s'", v)
	}
	if result.Session != session {
		t.Fatalf("expected '%s', got '%s", session, result.Session)
	}
	if idx != 8 {
		t.Fatalf("bad index: %d", idx)
	}

	// Now make an update without the session and make sure it gets applied
	// and doesn't take away the session (it is allowed to change the value).
	update = &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("stoleit"),
		EnterpriseMeta: fooMeta,
	}
	if err := s.KVSSet(7, update); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Fetch the kv pair and check.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 1 || result.ModifyIndex != 7 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "stoleit" {
		t.Fatalf("expected 'zoo', got '%s'", v)
	}
	if result.Session != session {
		t.Fatalf("expected session, got '%s", result.Session)
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// Setting a key same key in a different namespace should not fire the watch.
	testSetKey(t, s, 8, "foo", "yup", structs.DefaultEnterpriseMetaInDefaultPartition())
	if watchFired(ws) {
		t.Fatalf("watch should not fire for key in different namespace")
	}

	// Key in default namespace should not have value/idx of key in foo namespace
	idx, result, err = s.KVSGet(nil, "foo", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 8 || result.ModifyIndex != 8 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "yup" {
		t.Fatalf("expected 'yup', got '%s'", v)
	}
	if idx != 8 {
		t.Fatalf("bad index: %d", idx)
	}

	// Getting a key with wildcard namespace should yield an error
	_, result, err = s.KVSGet(nil, "foo", &structs.EnterpriseMeta{Namespace: "*"})
	if result != nil {
		t.Fatalf("should not be able to get a KV with wildcard namespace: %v", err)
	}
}

func TestStateStore_KVSList_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Listing an empty KVS returns nothing
	ws := memdb.NewWatchSet()
	idx, entries, err := s.KVSList(ws, "", &structs.EnterpriseMeta{Namespace: "*"})
	if idx != 0 || entries != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, entries, err)
	}

	// Create some KVS entries
	testSetKey(t, s, 1, "foo/bar", "bar", nil)
	testSetKey(t, s, 2, "foo/zip", "zip", &fooMeta)
	testSetKey(t, s, 3, "foo/zip/zorp", "zorp", &fooMeta)
	testSetKey(t, s, 4, "foo/bar/baz", "baz", nil)
	testSetKey(t, s, 5, "foo/bar/baz", "notbaz", &fooMeta)
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// List keys across all namespaces
	idx, entries, err = s.KVSList(nil, "", &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 5 {
		t.Fatalf("expected 5 kvs entries, got: %d", len(entries))
	}

	// List keys with a prefix across all namespaces
	idx, entries, err = s.KVSList(nil, "foo/bar", &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 kvs entries, got: %d", len(entries))
	}

	// List keys in foo
	idx, entries, err = s.KVSList(nil, "", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 kvs entries, got: %d", len(entries))
	}

	// List keys in default
	idx, entries, err = s.KVSList(nil, "", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 kvs entries, got: %d", len(entries))
	}

	// Try listing with a provided prefix in foo
	idx, entries, err = s.KVSList(nil, "foo/zip", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 3 {
		t.Fatalf("bad index: %d", idx)
	}
	if n := len(entries); n != 2 {
		t.Fatalf("expected 2 kvs entries, got: %d", n)
	}
	if entries[0].Key != "foo/zip" || entries[1].Key != "foo/zip/zorp" {
		t.Fatalf("bad: %+v, %+v", entries[0], entries[1])
	}

	// Delete a key that's present in 2 namespaces and make sure the index comes from the right tombstone.
	ws = memdb.NewWatchSet()
	_, _, err = s.KVSList(ws, "foo/bar/baz", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if err := s.KVSDelete(6, "foo/bar/baz", nil); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// This index should be the one for key creation
	idx, _, err = s.KVSList(nil, "foo/bar/baz", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// This should be the index on the tombstone, since deletion was in default namespace
	idx, _, err = s.KVSList(nil, "foo/bar/baz", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Set a different key to bump the index.
	testSetKey(t, s, 7, "zip/zop", "baz", nil)

	// Make sure we get the right index from the tombstone in the default namespace.
	idx, _, err = s.KVSList(nil, "foo/bar/baz", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Now reap the tombstones and make sure we get the latest index
	// since there are no matching keys.
	if err := s.ReapTombstones(8, 6); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err = s.KVSList(nil, "foo/bar/baz", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// List all the keys to make sure that index is also correct.
	idx, _, err = s.KVSList(nil, "", &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_KVSDelete_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Create some KV pairs
	testSetKey(t, s, 1, "foo/bar", "bar", &fooMeta)
	testSetKey(t, s, 2, "foo", "foo", &fooMeta)
	testSetKey(t, s, 3, "foo", "not foo", nil)

	// Should not be able to delete with wildcard namespace
	if err := s.KVSDelete(4, "foo", &structs.EnterpriseMeta{Namespace: "*"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	_, entries, err := s.KVSList(nil, "foo", &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(entries) < 3 {
		t.Fatalf("should not be able to delete with wildcard namespace")
	}

	// Call a delete on a specific key
	if err := s.KVSDelete(4, "foo", &fooMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// The entry was removed from the state store
	tx := s.db.Txn(false)
	defer tx.Abort()
	e, err := tx.First(tableKVs, indexID, Query{Value: "foo", EnterpriseMeta: fooMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e != nil {
		t.Fatalf("expected kvs entry to be deleted, got: %#v", e)
	}

	// Try fetching the other keys in same namespace to ensure they still exist
	e, err = tx.First(tableKVs, indexID, Query{Value: "foo/bar", EnterpriseMeta: fooMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil || string(e.(*structs.DirEntry).Value) != "bar" {
		t.Fatalf("bad kvs entry: %#v", e)
	}

	// Try fetching same key in default namespace to ensure it still exists
	e, err = tx.First(tableKVs, indexID, Query{Value: "foo"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil || string(e.(*structs.DirEntry).Value) != "not foo" {
		t.Fatalf("bad kvs entry: %#v", e)
	}

	// Check that the tombstone was created and that prevents the index
	// from sliding backwards.
	idx, _, err := s.KVSList(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}

	// Now reap the tombstone and watch the index revert to the remaining
	// foo/bar key's index.
	if err := s.ReapTombstones(5, 4); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err = s.KVSList(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_KVSDeleteCAS_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Create some KV keys
	testSetKey(t, s, 1, "bar", "foo", nil)
	testSetKey(t, s, 2, "bar", "bar", &fooMeta)
	testSetKey(t, s, 3, "baz", "baz", nil)

	// Do a CAS delete with an index lower than the entry
	// but equal to the same entry in the default namespace
	ok, err := s.KVSDeleteCAS(4, 1, "bar", &fooMeta)
	if ok || err != nil {
		t.Fatalf("expected (false, nil), got: (%v, %#v)", ok, err)
	}

	// Check that the index in foo ns is untouched and the entry
	// has not been deleted.
	idx, e, err := s.KVSGet(nil, "bar", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil {
		t.Fatalf("expected a kvs entry, got nil")
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Do another CAS delete, this time with the correct index
	// which should cause the delete to take place.
	ok, err = s.KVSDeleteCAS(4, 2, "bar", &fooMeta)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil), got: (%v, %#v)", ok, err)
	}

	// Entry was deleted and index was updated
	idx, e, err = s.KVSGet(nil, "bar", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e != nil {
		t.Fatalf("entry should be deleted")
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}

	// Check that the index in default ns is untouched and the entry
	// has not been deleted.
	idx, e, err = s.KVSGet(nil, "bar", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil {
		t.Fatalf("expected a kvs entry, got nil")
	}
	if idx != 3 {
		t.Fatalf("bad index: %d", idx)
	}

	// Add another key to bump the index.
	testSetKey(t, s, 5, "some/other/key", "baz", &fooMeta)

	// Now reap the tombstone and watch the index move up to the namespace
	// index since there are no matching keys.
	if err := s.ReapTombstones(6, 4); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err = s.KVSList(nil, "bar", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// A delete on a nonexistent key should be idempotent and not return an
	// error
	ok, err = s.KVSDeleteCAS(6, 2, "bar", &fooMeta)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil), got: (%v, %#v)", ok, err)
	}
	if idx := s.maxIndex(partitionedIndexEntryName(tableKVs, "default")); idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_KVSSetCAS_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Doing a CAS with a ModifyIndex of zero when no entry exists
	// performs the set and saves into the state store.
	entry := &structs.DirEntry{
		Key:   "foo",
		Value: []byte("foo"),
		RaftIndex: structs.RaftIndex{
			CreateIndex: 0,
			ModifyIndex: 0,
		},
		EnterpriseMeta: fooMeta,
	}
	ok, err := s.KVSSetCAS(1, entry)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil), got: (%#v, %#v)", ok, err)
	}

	// Entry was inserted
	idx, entry, err := s.KVSGet(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if string(entry.Value) != "foo" || entry.CreateIndex != 1 || entry.ModifyIndex != 1 {
		t.Fatalf("bad entry: %#v", entry)
	}
	if idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}

	// Entry should not be available when querying default namespace
	_, entry, err = s.KVSGet(nil, "foo", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if entry != nil {
		t.Fatalf("key should not be visible from another ns")
	}

	// Doing a CAS with a ModifyIndex of zero when an entry exists does not do anything.
	entry = &structs.DirEntry{
		Key:   "foo",
		Value: []byte("foo"),
		RaftIndex: structs.RaftIndex{
			CreateIndex: 0,
			ModifyIndex: 0,
		},
		EnterpriseMeta: fooMeta,
	}
	ok, err = s.KVSSetCAS(2, entry)
	if ok || err != nil {
		t.Fatalf("expected (false, nil), got: (%#v, %#v)", ok, err)
	}

	// Doing a CAS with a matching key and index, but different ns should do nothing.
	entry = &structs.DirEntry{
		Key:   "foo",
		Value: []byte("bar"),
		RaftIndex: structs.RaftIndex{
			CreateIndex: 1,
			ModifyIndex: 1,
		},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	}
	ok, err = s.KVSSetCAS(2, entry)
	if ok || err != nil {
		t.Fatalf("expected (false, nil), got: (%#v, %#v)", ok, err)
	}

	// Entry was not updated in the store
	idx, entry, err = s.KVSGet(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if string(entry.Value) != "foo" || entry.CreateIndex != 1 || entry.ModifyIndex != 1 {
		t.Fatalf("bad entry: %+v", entry)
	}
	if idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}

	// Doing a CAS with the proper index and ns should make the
	// modification.
	entry = &structs.DirEntry{
		Key:   "foo",
		Value: []byte("bar"),
		RaftIndex: structs.RaftIndex{
			CreateIndex: 1,
			ModifyIndex: 1,
		},
		EnterpriseMeta: fooMeta,
	}
	ok, err = s.KVSSetCAS(2, entry)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil), got: (%#v, %#v)", ok, err)
	}

	// Entry was updated
	idx, entry, err = s.KVSGet(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if string(entry.Value) != "bar" || entry.CreateIndex != 1 || entry.ModifyIndex != 2 {
		t.Fatalf("bad entry: %+v", entry)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Attempt to update the session in a different ns during the CAS
	testRegisterNode(t, s, 5, "node1")
	session := testUUID()
	if err := s.SessionCreate(6, &structs.Session{
		ID:   session,
		Node: "node1",
	}); err != nil {
		t.Fatalf("err: %s", err)
	}
	entry = &structs.DirEntry{
		Key:     "foo",
		Value:   []byte("locked"),
		Session: session,
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 4,
		},
		EnterpriseMeta: fooMeta,
	}
	ok, err = s.KVSLock(6, entry)
	if ok || (err == nil && !strings.Contains(err.Error(), "invalid session")) {
		t.Fatalf("acquired lock with session in a different namespace")
	}

	// Attempt to update the session in the right ns during the CAS
	session = testUUID()
	if err := s.SessionCreate(6, &structs.Session{
		ID:             session,
		Node:           "node1",
		EnterpriseMeta: fooMeta,
	}); err != nil {
		t.Fatalf("err: %s", err)
	}
	entry = &structs.DirEntry{
		Key:     "foo",
		Value:   []byte("locked"),
		Session: session,
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 4,
		},
		EnterpriseMeta: fooMeta,
	}
	ok, err = s.KVSLock(6, entry)
	if !ok || err != nil {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}
	entry = &structs.DirEntry{
		Key:   "foo",
		Value: []byte("locked"),
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 6,
		},
		EnterpriseMeta: fooMeta,
	}
	ok, err = s.KVSSetCAS(7, entry)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil), got: (%#v, %#v)", ok, err)
	}

	// Entry was updated, and the lock status should have stayed the same.
	idx, entry, err = s.KVSGet(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if string(entry.Value) != "locked" || entry.CreateIndex != 1 || entry.ModifyIndex != 7 ||
		entry.Session != session {
		t.Fatalf("bad entry: %+v", entry)
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_KVSDeleteTree_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Create kvs entries in the state store.
	testSetKey(t, s, 1, "foo/bar", "bar", &fooMeta)
	testSetKey(t, s, 2, "foo/bar/baz", "baz", nil)
	testSetKey(t, s, 3, "foo/bar/zip", "zip", &fooMeta)
	testSetKey(t, s, 4, "foo/zorp", "zorp", &fooMeta)

	// Check that all the matching keys were deleted
	{
		tx := s.db.Txn(false)
		defer tx.Abort()
		// Index in different ns should be unaffected
		if idx := kvsMaxIndex(tx, *structs.DefaultEnterpriseMetaInDefaultPartition()); idx != 2 {
			t.Fatalf("bad index: %d", idx)
		}
	}

	// Calling tree deletion which affects nothing does not
	// modify the table index.
	if err := s.KVSDeleteTree(9, "bar", &fooMeta); err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx := s.maxIndex(partitionedIndexEntryName(tableKVs, "default")); idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}

	// Call tree deletion with a nested prefix.
	if err := s.KVSDeleteTree(5, "foo/bar", &fooMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Check that all the matching keys were deleted
	tx := s.db.Txn(false)
	defer tx.Abort()

	_, entries, err := s.KVSList(nil, "", &fooMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(entries) != 1 && entries[0].Key != "foo/zorp" {
		t.Fatalf("only expected entry 'foo/zorp', but got: %+v", entries)
	}

	// Index should be updated if modifications are made
	if idx := kvsMaxIndex(tx, fooMeta); idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// Index in different ns should be unaffected
	if idx := kvsMaxIndex(tx, *structs.DefaultEnterpriseMetaInDefaultPartition()); idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Check that the tombstones ware created and that prevents the index
	// from sliding backwards.
	idx, _, err := s.KVSList(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// Now reap the tombstones and watch the index revert to the remaining
	// foo/zorp key's index.
	if err := s.ReapTombstones(6, 5); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err = s.KVSList(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}

	// Default namespace should still remain unaffected by these changes
	idx, _, err = s.KVSList(nil, "foo", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_KVSLock_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Make a session.
	testRegisterNode(t, s, 2, "node1")
	session1 := testUUID()
	if err := s.SessionCreate(3, &structs.Session{
		ID:             session1,
		Node:           "node1",
		EnterpriseMeta: fooMeta,
	}); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Attempting to lock in a different namespace should fail
	ok, err := s.KVSLock(4, &structs.DirEntry{
		Key:     "foo",
		Value:   []byte("foo"),
		Session: session1,
	})
	if ok || err == nil || !strings.Contains(err.Error(), "invalid session") {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}

	// Attempting to lock with wildcard namespace should fail
	ok, err = s.KVSLock(4, &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("foo"),
		Session:        session1,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
	})
	if ok || err == nil || !strings.Contains(err.Error(), "cannot query using wildcard namespace") {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}

	// Locking a key in the same namespace as the session should succeed
	ok, err = s.KVSLock(4, &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("foo"),
		Session:        session1,
		EnterpriseMeta: fooMeta,
	})
	if !ok || err != nil {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}

	// Make sure the indexes got set properly.
	idx, result, err := s.KVSGet(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.LockIndex != 1 || result.CreateIndex != 4 || result.ModifyIndex != 4 ||
		string(result.Value) != "foo" {
		t.Fatalf("bad entry: %#v", result)
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}

	// Should not be able to unlock the key from the default namespace
	_, err = s.KVSUnlock(6, &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("baz"),
		Session:        session1,
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	_, result, err = s.KVSGet(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.LockIndex != 1 || result.CreateIndex != 4 || result.ModifyIndex != 4 {
		t.Fatalf("key in foo Namespace no longer locked")
	}

	// Should not be able to unlock the key with a wildcard namespace
	_, err = s.KVSUnlock(6, &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("baz"),
		Session:        session1,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
	})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	_, result, err = s.KVSGet(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.LockIndex != 1 || result.CreateIndex != 4 || result.ModifyIndex != 4 {
		t.Fatalf("key in foo Namespace no longer locked")
	}
}

func TestStateStore_KVS_Snapshot_Restore_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Build up some entries to seed.
	entries := structs.DirEntries{
		&structs.DirEntry{
			Key:   "bar/a",
			Value: []byte("one"),
		},
		&structs.DirEntry{
			Key:   "bar/c",
			Value: []byte("three"),
		},
		&structs.DirEntry{
			Key:            "aaa",
			Flags:          23,
			Value:          []byte("hello"),
			EnterpriseMeta: fooMeta,
		},
		&structs.DirEntry{
			Key:            "bar/b",
			Value:          []byte("two"),
			EnterpriseMeta: fooMeta,
		},
	}
	for i, entry := range entries {
		if err := s.KVSSet(uint64(i+1), entry); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	// Make a node and session so we can test a locked key.
	testRegisterNode(t, s, 5, "node1")
	session := testUUID()
	if err := s.SessionCreate(6, &structs.Session{ID: session, Node: "node1"}); err != nil {
		t.Fatalf("err: %s", err)
	}
	entries[1].Session = session
	if ok, err := s.KVSLock(7, entries[1]); !ok || err != nil {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}

	// This is required for the compare later.
	entries[1].LockIndex = 1

	// Snapshot the keys.
	snap := s.Snapshot()
	defer snap.Close()

	// Alter the real state store.
	if err := s.KVSSet(8, &structs.DirEntry{
		Key:            "aaa",
		Value:          []byte("nope"),
		EnterpriseMeta: fooMeta,
	}); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Verify the snapshot.
	if idx := snap.LastIndex(); idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}
	iter, err := snap.KVs()
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	var dump structs.DirEntries
	for entry := iter.Next(); entry != nil; entry = iter.Next() {
		dump = append(dump, entry.(*structs.DirEntry))
	}
	assert.Equal(t, entries, dump)

	// Restore the values into a new state store.
	func() {
		s := testStateStore(t)
		if err := s.writeTestEntMeta(); err != nil {
			t.Fatalf("unexpected err: %v", err)
		}

		restore := s.Restore()
		for _, entry := range dump {
			if err := restore.KVS(entry); err != nil {
				t.Fatalf("err: %s", err)
			}
		}
		restore.Commit()

		// Read the restored keys back out and verify they match.
		idx, res, err := s.KVSList(nil, "", &structs.EnterpriseMeta{Namespace: "*"})
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if idx != 7 {
			t.Fatalf("bad index: %d", idx)
		}
		assert.Equal(t, entries, res)

		// Check that the index was updated.
		if idx := s.maxIndex(partitionedIndexEntryName(tableKVs, "default")); idx != 7 {
			t.Fatalf("bad index: %d", idx)
		}
	}()
}

func TestStateStore_Tombstone_Snapshot_Restore_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Insert a key and then delete it to create a tombstone.
	testSetKey(t, s, 1, "foo/bar", "bar", nil)
	testSetKey(t, s, 2, "foo/bar/baz", "bar", &fooMeta)
	testSetKey(t, s, 3, "foo/bar/zoo", "bar", &fooMeta)
	if err := s.KVSDelete(4, "foo/bar", nil); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Insert the same key in the default namespace then delete it
	testSetKey(t, s, 5, "foo/bar", "not bar", &fooMeta)
	if err := s.KVSDelete(6, "foo/bar", &fooMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Snapshot the Tombstones.
	snap := s.Snapshot()
	defer snap.Close()

	// Alter the real state store, reaping tombstones across two namespaces
	if err := s.ReapTombstones(7, 6); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err := s.KVSList(nil, "foo", &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 3 {
		t.Fatalf("bad index: %d", idx)
	}

	// Verify the snapshot.
	stones, err := snap.Tombstones()
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	var dump []*Tombstone
	for stone := stones.Next(); stone != nil; stone = stones.Next() {
		dump = append(dump, stone.(*Tombstone))
	}
	if len(dump) != 2 {
		t.Fatalf("bad %#v", dump)
	}
	for _, d := range dump {
		if d.Key != "foo/bar" {
			t.Fatalf("wrong key in graveyard")
		}
		if d.Namespace == "foo" && d.Index != 6 {
			t.Fatalf("bad index, got %d, expected %d", d.Index, 6)
		}
		if d.Namespace == pbnamespace.DefaultName && d.Index != 4 {
			t.Fatalf("bad index, got %d, expected %d", d.Index, 4)
		}
	}

	// Restore the values into a new state store.
	func() {
		s := testStateStore(t)
		restore := s.Restore()
		for _, stone := range dump {
			if err := restore.Tombstone(stone); err != nil {
				t.Fatalf("err: %s", err)
			}
		}
		restore.Commit()

		// See if the stone works properly in a list query.
		idx, _, err := s.KVSList(nil, "foo", &structs.EnterpriseMeta{Namespace: "*"})
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if idx != 6 {
			t.Fatalf("bad index: %d", idx)
		}

		// Make sure it reaps correctly. We should still get a 4 for
		// the index here because it will be using the last index from
		// the tombstone table.
		if err := s.ReapTombstones(7, 6); err != nil {
			t.Fatalf("err: %s", err)
		}
		idx, _, err = s.KVSList(nil, "foo", &structs.EnterpriseMeta{Namespace: "*"})
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if idx != 6 {
			t.Fatalf("bad index: %d", idx)
		}

		// But make sure the tombstones are actually gone.
		snap := s.Snapshot()
		defer snap.Close()
		stones, err := snap.Tombstones()
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if stones.Next() != nil {
			t.Fatalf("unexpected extra tombstones")
		}
	}()
}

func TestStateStore_GC_Partitioned(t *testing.T) {
	// Build up a fast GC.
	ttl := 10 * time.Millisecond
	gran := 5 * time.Millisecond
	gc, err := NewTombstoneGC(ttl, gran)
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo", Partition: "foo-part"}

	// Enable it and attach it to the state store.
	gc.SetEnabled(true)
	s := NewStateStore(gc)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create some KV pairs that are duplicated across two namespaces
	// The index that comes back should never be the one for a key in a different namespace
	testSetKey(t, s, 1, "foo/bar", "bar", &fooMeta)
	testSetKey(t, s, 2, "foo/bar", "bar", nil)

	testSetKey(t, s, 3, "foo/baz", "bar", &fooMeta)
	testSetKey(t, s, 4, "foo/baz", "bar", nil)

	testSetKey(t, s, 5, "foo/moo", "bar", &fooMeta)
	testSetKey(t, s, 6, "foo/moo", "bar", nil)

	// Delete a key and make sure the GC sees it.
	if err := s.KVSDelete(7, "foo/bar", nil); err != nil {
		t.Fatalf("err: %s", err)
	}
	select {
	case idx := <-gc.ExpireCh():
		if idx != 7 {
			t.Fatalf("bad index: %d", idx)
		}
	case <-time.After(2 * ttl):
		t.Fatalf("GC never fired")
	}

	// Check for the same behavior with a tree delete.
	if err := s.KVSDeleteTree(7, "foo/baz", nil); err != nil {
		t.Fatalf("err: %s", err)
	}
	select {
	case idx := <-gc.ExpireCh():
		if idx != 7 {
			t.Fatalf("bad index: %d", idx)
		}
	case <-time.After(2 * ttl):
		t.Fatalf("GC never fired")
	}

	// Check for the same behavior with a CAS delete.
	if ok, err := s.KVSDeleteCAS(8, 6, "foo/moo", nil); !ok || err != nil {
		t.Fatalf("err: %v", err)
	}
	select {
	case idx := <-gc.ExpireCh():
		if idx != 8 {
			t.Fatalf("bad index: %d", idx)
		}
	case <-time.After(2 * ttl):
		t.Fatalf("GC never fired")
	}
}

func TestStateStore_KVSSet_KVSGet_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Namespace: "foo", Partition: "foo-part"}

	// Get on an nonexistent key returns nil.
	ws := memdb.NewWatchSet()
	idx, result, err := s.KVSGet(ws, "foo", nil)
	if result != nil || err != nil || idx != 0 {
		t.Fatalf("expected (0, nil, nil), got : (%#v, %#v, %#v)", idx, result, err)
	}

	// Write a new K/V entry to the store.
	entry := &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("bar"),
		EnterpriseMeta: fooMeta,
	}
	if err := s.KVSSet(1, entry); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	// Writing to a non-existent namespace returns an error
	entry.Namespace = "dne"
	err = s.KVSSet(1, entry)
	if err == nil && !strings.Contains(err.Error(), "does not exist") {
		t.Fatal("expected err inserting into ns that doesn't exist")
	}

	// Get on a nonexistent namespace returns nil
	idx, result, err = s.KVSGet(nil, "foo", &structs.EnterpriseMeta{Namespace: "dne"})
	if result != nil || err != nil || idx != 0 {
		t.Fatalf("expected (0, nil, nil), got : (%#v, %#v, %#v)", idx, result, err)
	}

	// Get to the wrong namespace returns nil
	_, result, err = s.KVSGet(nil, "foo", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result != nil {
		t.Fatalf("expected nil, got %+v", result)
	}

	// Retrieve the K/V entry again.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result == nil {
		t.Fatalf("expected k/v pair, got nothing")
	}
	if idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}

	// Check that the index was injected into the result.
	if result.CreateIndex != 1 || result.ModifyIndex != 1 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}

	// Check that the value matches.
	if v := string(result.Value); v != "bar" {
		t.Fatalf("expected 'bar', got: '%s'", v)
	}

	// Updating the entry works and changes the index.
	update := &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("baz"),
		EnterpriseMeta: fooMeta,
	}
	if err := s.KVSSet(2, update); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	// Fetch the kv pair and check.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 1 || result.ModifyIndex != 2 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "baz" {
		t.Fatalf("expected 'baz', got '%s'", v)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	testRegisterNodeWithPartition(t, s, 3, "node1", fooMeta.Partition)
	defaultSession := testUUID()
	if err := s.SessionCreate(4, &structs.Session{
		ID:             defaultSession,
		Node:           "node1",
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(fooMeta.PartitionOrDefault()),
	}); err != nil {
		t.Fatalf("err: %s", err)
	}
	update = &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("locked"),
		Session:        defaultSession,
		EnterpriseMeta: fooMeta,
	}
	ok, err := s.KVSLock(6, update)
	if ok || err == nil || !strings.Contains(err.Error(), "invalid session") {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}
	if watchFired(ws) {
		t.Fatalf("watch should not have fired")
	}

	// Make a real session and then lock the key to set the session.
	session := testUUID()
	if err := s.SessionCreate(7, &structs.Session{ID: session, Node: "node1", EnterpriseMeta: fooMeta}); err != nil {
		t.Fatalf("err: %s", err)
	}
	update = &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("locked"),
		Session:        session,
		EnterpriseMeta: fooMeta,
	}
	ok, err = s.KVSLock(8, update)
	if !ok || err != nil {
		t.Fatalf("didn't get the lock: %v %s", ok, err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Fetch the kv pair and check.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 1 || result.ModifyIndex != 8 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "locked" {
		t.Fatalf("expected 'zoo', got '%s'", v)
	}
	if result.Session != session {
		t.Fatalf("expected '%s', got '%s", session, result.Session)
	}
	if idx != 8 {
		t.Fatalf("bad index: %d", idx)
	}

	// Now make an update without the session and make sure it gets applied
	// and doesn't take away the session (it is allowed to change the value).
	update = &structs.DirEntry{
		Key:            "foo",
		Value:          []byte("stoleit"),
		EnterpriseMeta: fooMeta,
	}
	if err := s.KVSSet(7, update); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Fetch the kv pair and check.
	ws = memdb.NewWatchSet()
	idx, result, err = s.KVSGet(ws, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 1 || result.ModifyIndex != 7 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "stoleit" {
		t.Fatalf("expected 'zoo', got '%s'", v)
	}
	if result.Session != session {
		t.Fatalf("expected session, got '%s", result.Session)
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// Setting a key same key in a different namespace should not fire the watch.
	testSetKey(t, s, 8, "foo", "yup", structs.DefaultEnterpriseMetaInDefaultPartition())
	if watchFired(ws) {
		t.Fatalf("watch should not fire for key in different namespace")
	}

	// Key in default namespace should not have value/idx of key in foo namespace
	idx, result, err = s.KVSGet(nil, "foo", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result.CreateIndex != 8 || result.ModifyIndex != 8 {
		t.Fatalf("bad index: %d, %d", result.CreateIndex, result.ModifyIndex)
	}
	if v := string(result.Value); v != "yup" {
		t.Fatalf("expected 'yup', got '%s'", v)
	}
	if idx != 8 {
		t.Fatalf("bad index: %d", idx)
	}

	// Getting a key with wildcard namespace should yield an error
	_, result, err = s.KVSGet(nil, "foo", &structs.EnterpriseMeta{Namespace: "*"})
	if result != nil {
		t.Fatalf("should not be able to get a KV with wildcard namespace: %v", err)
	}
}

func TestStateStore_KVSList_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Partition: "foo-part"}

	// Listing an empty KVS returns nothing
	ws := memdb.NewWatchSet()
	idx, entries, err := s.KVSList(ws, "", &structs.EnterpriseMeta{Partition: "foo-part", Namespace: "*"})
	if idx != 0 || entries != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, entries, err)
	}

	// Create some KVS entries
	testSetKey(t, s, 1, "foo/bar", "bar", nil)
	testSetKey(t, s, 2, "foo/zip", "zip", &fooMeta)
	testSetKey(t, s, 3, "foo/zip/zorp", "zorp", &fooMeta)
	testSetKey(t, s, 4, "foo/bar/baz", "baz", nil)
	testSetKey(t, s, 5, "foo/bar/baz", "notbaz", &fooMeta)
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// List keys across all namespaces
	idx, entries, err = s.KVSList(nil, "", &structs.EnterpriseMeta{Partition: "foo-part", Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 5 kvs entries, got: %d", len(entries))
	}

	// List keys with a prefix across all namespaces
	idx, entries, err = s.KVSList(nil, "foo/bar", &structs.EnterpriseMeta{Partition: "foo-part", Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 3 kvs entries, got: %d", len(entries))
	}

	// List keys in foo
	idx, entries, err = s.KVSList(nil, "", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 kvs entries, got: %d", len(entries))
	}

	// List keys in default
	idx, entries, err = s.KVSList(nil, "", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 kvs entries, got: %d", len(entries))
	}

	// Try listing with a provided prefix in foo
	idx, entries, err = s.KVSList(nil, "foo/zip", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 3 {
		t.Fatalf("bad index: %d", idx)
	}
	if n := len(entries); n != 2 {
		t.Fatalf("expected 2 kvs entries, got: %d", n)
	}
	if entries[0].Key != "foo/zip" || entries[1].Key != "foo/zip/zorp" {
		t.Fatalf("bad: %+v, %+v", entries[0], entries[1])
	}

	// Delete a key that's present in 2 namespaces and make sure the index comes from the right tombstone.
	ws = memdb.NewWatchSet()
	_, _, err = s.KVSList(ws, "foo/bar/baz", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if err := s.KVSDelete(6, "foo/bar/baz", nil); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// This index should be the one for key creation
	idx, _, err = s.KVSList(nil, "foo/bar/baz", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// This should be the index on the tombstone, since deletion was in default namespace
	idx, _, err = s.KVSList(nil, "foo/bar/baz", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Set a different key to bump the index.
	testSetKey(t, s, 7, "zip/zop", "baz", nil)

	// Make sure we get the right index from the tombstone in the default namespace.
	idx, _, err = s.KVSList(nil, "foo/bar/baz", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Now reap the tombstones and make sure we get the latest index
	// since there are no matching keys.
	if err := s.ReapTombstones(8, 6); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err = s.KVSList(nil, "foo/bar/baz", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// List all the keys to make sure that index is also correct.
	idx, _, err = s.KVSList(nil, "", &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_KVSDelete_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Partition: "foo-part"}

	// Create some KV pairs
	testSetKey(t, s, 1, "foo/bar", "bar", &fooMeta)
	testSetKey(t, s, 2, "foo", "foo", &fooMeta)
	testSetKey(t, s, 3, "foo", "not foo", nil)

	// Should not be able to delete with wildcard namespace
	if err := s.KVSDelete(4, "foo", &structs.EnterpriseMeta{Partition: "foo-part", Namespace: "*"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	_, entries, err := s.KVSList(nil, "foo", &structs.EnterpriseMeta{Partition: "foo-part", Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(entries) < 2 {
		t.Fatalf("should not be able to delete with wildcard namespace")
	}

	// Call a delete on a specific key
	if err := s.KVSDelete(4, "foo", &fooMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// The entry was removed from the state store
	tx := s.db.Txn(false)
	defer tx.Abort()
	e, err := tx.First(tableKVs, indexID, Query{Value: "foo", EnterpriseMeta: fooMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e != nil {
		t.Fatalf("expected kvs entry to be deleted, got: %#v", e)
	}

	// Try fetching the other keys in same namespace to ensure they still exist
	e, err = tx.First(tableKVs, indexID, Query{Value: "foo/bar", EnterpriseMeta: fooMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil || string(e.(*structs.DirEntry).Value) != "bar" {
		t.Fatalf("bad kvs entry: %#v", e)
	}

	// Try fetching same key in default namespace to ensure it still exists
	e, err = tx.First(tableKVs, indexID, Query{Value: "foo"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil || string(e.(*structs.DirEntry).Value) != "not foo" {
		t.Fatalf("bad kvs entry: %#v", e)
	}

	// Check that the tombstone was created and that prevents the index
	// from sliding backwards.
	idx, _, err := s.KVSList(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}

	// Now reap the tombstone and watch the index revert to the remaining
	// foo/bar key's index.
	if err := s.ReapTombstones(5, 4); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err = s.KVSList(nil, "foo", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_KVSDeleteCAS_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	fooMeta := structs.EnterpriseMeta{Partition: "foo-part"}

	// Create some KV keys
	testSetKey(t, s, 1, "bar", "foo", nil)
	testSetKey(t, s, 2, "bar", "bar", &fooMeta)
	testSetKey(t, s, 3, "baz", "baz", nil)

	// Do a CAS delete with an index lower than the entry
	// but equal to the same entry in the default namespace
	ok, err := s.KVSDeleteCAS(4, 1, "bar", &fooMeta)
	if ok || err != nil {
		t.Fatalf("expected (false, nil), got: (%v, %#v)", ok, err)
	}

	// Check that the index in foo ns is untouched and the entry
	// has not been deleted.
	idx, e, err := s.KVSGet(nil, "bar", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil {
		t.Fatalf("expected a kvs entry, got nil")
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Do another CAS delete, this time with the correct index
	// which should cause the delete to take place.
	ok, err = s.KVSDeleteCAS(4, 2, "bar", &fooMeta)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil), got: (%v, %#v)", ok, err)
	}

	// Entry was deleted and index was updated
	idx, e, err = s.KVSGet(nil, "bar", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e != nil {
		t.Fatalf("entry should be deleted")
	}
	if idx != 4 {
		t.Fatalf("bad index: %d", idx)
	}

	// Check that the index in default ns is untouched and the entry
	// has not been deleted.
	idx, e, err = s.KVSGet(nil, "bar", nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if e == nil {
		t.Fatalf("expected a kvs entry, got nil")
	}
	if idx != 3 {
		t.Fatalf("bad index: %d", idx)
	}

	// Add another key to bump the index.
	testSetKey(t, s, 5, "some/other/key", "baz", &fooMeta)

	// Now reap the tombstone and watch the index move up to the namespace
	// index since there are no matching keys.
	if err := s.ReapTombstones(6, 4); err != nil {
		t.Fatalf("err: %s", err)
	}
	idx, _, err = s.KVSList(nil, "bar", &fooMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// A delete on a nonexistent key should be idempotent and not return an
	// error
	ok, err = s.KVSDeleteCAS(6, 2, "bar", &fooMeta)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil), got: (%v, %#v)", ok, err)
	}
	if idx := s.maxIndex(partitionedIndexEntryName(tableKVs, "foo-part")); idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
}
