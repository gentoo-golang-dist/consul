//go:build consulent
// +build consulent

package api

import (
	"bytes"
	"context"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAPI_ClientPutGetDelete_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	kv := c.KV()

	s.WaitForSerfCheck(t)
	key := testKey()
	value := []byte("test")

	queryOpts := QueryOptions{Namespace: "foo"}
	writeOpts := WriteOptions{Namespace: "dne"}

	// Put a key to a namespace that doesn't exist
	p := &KVPair{Key: key, Flags: 42, Value: value}
	_, err := kv.Put(p, &writeOpts)
	if err == nil && !strings.Contains(err.Error(), "invalid namespace") {
		t.Fatalf("err: %v", err)
	}

	// Put a key to a valid namespace
	writeOpts.Namespace = "foo"
	p = &KVPair{Key: key, Flags: 42, Value: value}
	if _, err := kv.Put(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Get should work
	pair, meta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if !bytes.Equal(pair.Value, value) {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if pair.Namespace != queryOpts.Namespace {
		t.Fatalf("unexpected ns: %v", pair.Namespace)
	}
	if pair.Flags != 42 {
		t.Fatalf("unexpected flag: %#v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected index: %#v", meta)
	}

	// Delete
	if _, err := kv.Delete(key, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Get should fail
	pair, _, err = kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair != nil {
		t.Fatalf("unexpected value: %#v", pair)
	}
}

func TestAPI_ClientList_DeleteRecurse_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	kv := c.KV()

	// Generate some test keys
	prefix := testKey()
	var keys []string
	for i := 0; i < 100; i++ {
		keys = append(keys, path.Join(prefix, testKey()))
	}

	// Set values
	value := []byte("test")
	for i, key := range keys {
		opts := WriteOptions{}
		if i%2 == 0 {
			opts.Namespace = "foo"
		}

		p := &KVPair{Key: key, Value: value}
		if _, err := kv.Put(p, &opts); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// List the values
	pairs, meta, err := kv.List(prefix, &QueryOptions{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != len(keys) {
		t.Fatalf("got %d keys", len(pairs))
	}
	for _, pair := range pairs {
		if !bytes.Equal(pair.Value, value) {
			t.Fatalf("unexpected value: %#v", pair)
		}
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}

	// Delete all from foo
	if _, err := kv.DeleteTree(prefix, &WriteOptions{Namespace: "foo"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// List the values in foo
	pairs, _, err = kv.List(prefix, &QueryOptions{Namespace: "foo"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != 0 {
		t.Fatalf("got %d keys", len(pairs))
	}

	// List the values in default ns
	pairs, _, err = kv.List(prefix, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) == 0 {
		t.Fatalf("expected multiple entries")
	}
}

func TestAPI_ClientDeleteCAS_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Namespace: "foo"}
	writeOpts := WriteOptions{Namespace: "foo"}

	kv := c.KV()

	// Put the key, once in default ns and once in foo ns
	key := testKey()
	value := []byte("foo val")
	p := &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	value = []byte("default val")
	p = &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, nil); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	// Get should work for foo ns
	fooPair, fooMeta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if fooPair == nil {
		t.Fatalf("expected value: %#v", fooPair)
	}
	if fooMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", fooMeta)
	}

	// Get should work for default ns
	defaultPair, defaultMeta, err := kv.Get(key, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if defaultPair == nil {
		t.Fatalf("expected value: %#v", defaultPair)
	}
	if defaultMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", defaultMeta)
	}

	// CAS update with bad index
	p.ModifyIndex = defaultPair.ModifyIndex
	if work, _, err := kv.DeleteCAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if work {
		t.Fatalf("unexpected CAS")
	}

	// CAS update with valid index
	p.ModifyIndex = fooPair.ModifyIndex
	if work, _, err := kv.DeleteCAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("unexpected CAS failure")
	}
}

func TestAPI_ClientCAS_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Namespace: "foo"}
	writeOpts := WriteOptions{Namespace: "foo"}

	kv := c.KV()

	// Put the key, once in default ns and once in foo ns
	key := testKey()
	value := []byte("foo val")
	p := &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	value = []byte("default val")
	p = &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, nil); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	// Get should work for foo ns
	fooPair, fooMeta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if fooPair == nil {
		t.Fatalf("expected value: %#v", fooPair)
	}
	if fooMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", fooMeta)
	}

	// Get should work for default ns
	defaultPair, defaultMeta, err := kv.Get(key, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if defaultPair == nil {
		t.Fatalf("expected value: %#v", defaultPair)
	}
	if defaultMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", defaultMeta)
	}

	// CAS update with bad index
	p.ModifyIndex = defaultPair.ModifyIndex
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if work {
		t.Fatalf("unexpected CAS")
	}

	// CAS update with valid index
	p.ModifyIndex = fooPair.ModifyIndex
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("unexpected CAS failure")
	}
}

func TestAPI_ClientWatchGet_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Namespace: "foo"}
	writeOpts := WriteOptions{Namespace: "foo"}

	kv := c.KV()

	s.WaitForSerfCheck(t)
	// Get a get without a key
	key := testKey()
	pair, meta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair != nil {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}

	// Put the same key with different values/flags into default and foo namespaces
	value := []byte("foo val")
	doneCh := make(chan error)
	go func() {
		kv := c.KV()

		time.Sleep(100 * time.Millisecond)
		p := &KVPair{Key: key, Flags: 42, Value: value}
		if _, err := kv.Put(p, &writeOpts); err != nil {
			doneCh <- err
			return
		}

		p = &KVPair{Key: key, Flags: 41, Value: []byte("default val")}
		if _, err := kv.Put(p, nil); err != nil {
			doneCh <- err
			return
		}
		doneCh <- nil
	}()

	// Get should work
	queryOpts.WaitIndex = meta.LastIndex
	pair, meta2, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if !bytes.Equal(pair.Value, value) {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if pair.Namespace != queryOpts.Namespace {
		t.Fatalf("unexpected ns: %v", pair.Namespace)
	}
	if pair.Flags != 42 {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if meta2.LastIndex <= meta.LastIndex {
		t.Fatalf("unexpected value: %#v", meta2)
	}

	// Block until put finishes to avoid a race between it and deferred s.Stop()
	if err := <-doneCh; err != nil {
		t.Fatalf("goroutine failed with: %v", err.Error())
	}
}

func TestAPI_ClientWatchList_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Namespace: "foo"}
	writeOpts := WriteOptions{Namespace: "foo"}

	kv := c.KV()

	// Do a get without a key
	prefix := testKey()
	key := path.Join(prefix, testKey())
	pairs, meta, err := kv.List(prefix, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != 0 {
		t.Fatalf("unexpected value: %#v", pairs)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("expected index > 0")
	}

	// Put the same key with different values/flags into default and foo namespaces
	value := []byte("foo val")
	doneCh := make(chan error)
	go func() {
		kv := c.KV()

		time.Sleep(100 * time.Millisecond)
		p := &KVPair{Key: key, Flags: 42, Value: value}
		if _, err := kv.Put(p, &writeOpts); err != nil {
			doneCh <- err
			return
		}

		p = &KVPair{Key: key, Flags: 41, Value: []byte("default val")}
		if _, err := kv.Put(p, nil); err != nil {
			doneCh <- err
			return
		}
		doneCh <- nil
	}()

	// Get should work and only return key in foo ns
	queryOpts.WaitIndex = meta.LastIndex
	pairs, meta2, err := kv.List(prefix, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != 1 {
		t.Fatalf("expected value: %#v", pairs)
	}
	if !bytes.Equal(pairs[0].Value, value) {
		t.Fatalf("unexpected value: %#v", pairs)
	}
	if pairs[0].Flags != 42 {
		t.Fatalf("unexpected value: %#v", pairs)
	}
	if meta2.LastIndex <= meta.LastIndex {
		t.Fatalf("unexpected value: %#v", meta2)
	}

	// Block until put finishes to avoid a race between it and deferred s.Stop()
	if err := <-doneCh; err != nil {
		t.Fatalf("goroutine failed with: %v", err.Error())
	}
}

func TestAPI_ClientAcquireRelease_Namespaced(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Namespace: "foo"}
	writeOpts := WriteOptions{Namespace: "foo"}

	session := c.Session()
	kv := c.KV()

	// Make a session in foo ns
	id, _, err := session.CreateNoChecks(nil, &writeOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(id, &writeOpts)

	// Try to acquire the key in a different (default) ns
	key := testKey()
	value := []byte("test")
	p := &KVPair{Key: key, Value: value, Session: id}
	_, _, err = kv.Acquire(p, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid session") {
		t.Fatalf("err: %v", err)
	}

	// Try to acquire the key in foo ns
	if work, _, err := kv.Acquire(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("Lock failure")
	}

	// Get should work
	pair, meta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if pair.LockIndex != 1 {
		t.Fatalf("Expected lock: %v", pair)
	}
	if pair.Session != id {
		t.Fatalf("Expected lock: %v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}

	// Release
	if work, _, err := kv.Release(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("Release fail")
	}

	// Get should work
	pair, meta, err = kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if pair.LockIndex != 1 {
		t.Fatalf("Expected lock: %v", pair)
	}
	if pair.Session != "" {
		t.Fatalf("Expected unlock: %v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}
}

// TODO (namespaces) (txn) Add KV Client Txn tests

func TestAPI_ClientPutGetDelete_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()

	partition := AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	partition = AdminPartition{Name: "dne-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	ns := c.Namespaces()
	if _, _, err := ns.Create(&Namespace{Name: "foo"}, &WriteOptions{Partition: "foo-part"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	kv := c.KV()

	s.WaitForSerfCheck(t)
	key := testKey()
	value := []byte("test")

	queryOpts := QueryOptions{Namespace: "foo", Partition: "foo-part"}
	writeOpts := WriteOptions{Namespace: "foo", Partition: "dne-part"}

	// Put a key to a namespace that doesn't exist in partition
	p := &KVPair{Key: key, Flags: 42, Value: value}
	_, err := kv.Put(p, &writeOpts)
	if err == nil && !strings.Contains(err.Error(), "invalid namespace") {
		t.Fatalf("err: %v", err)
	}

	// Put a key to a partition that doesn't exist
	writeOpts.Partition = "foobar-part"
	p = &KVPair{Key: key, Flags: 42, Value: value}
	_, err = kv.Put(p, &writeOpts)
	if err == nil && !strings.Contains(err.Error(), "invalid namespace") {
		t.Fatalf("err: %v", err)
	}

	// Put a key to a valid partition
	writeOpts.Partition = "foo-part"

	p = &KVPair{Key: key, Flags: 42, Value: value}
	if _, err := kv.Put(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Get should work
	pair, meta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if !bytes.Equal(pair.Value, value) {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if pair.Namespace != queryOpts.Namespace {
		t.Fatalf("unexpected ns: %v", pair.Namespace)
	}
	if pair.Flags != 42 {
		t.Fatalf("unexpected flag: %#v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected index: %#v", meta)
	}

	// Delete
	if _, err := kv.Delete(key, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Get should fail
	pair, _, err = kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair != nil {
		t.Fatalf("unexpected value: %#v", pair)
	}
}

func TestAPI_ClientList_DeleteRecurse_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()

	partition := AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	kv := c.KV()

	// Generate some test keys
	prefix := testKey()
	var keys []string
	for i := 0; i < 100; i++ {
		keys = append(keys, path.Join(prefix, testKey()))
	}

	// Set values
	value := []byte("test")
	for i, key := range keys {
		opts := WriteOptions{}
		opts.Partition = "foo-part"
		if i%2 == 0 {
			opts.Partition = "default"
		}

		p := &KVPair{Key: key, Value: value}
		if _, err := kv.Put(p, &opts); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// List the values
	pairs, meta, err := kv.List(prefix, &QueryOptions{Partition: "foo-part"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	require.Len(t, pairs, len(keys)/2)
	for _, pair := range pairs {
		if !bytes.Equal(pair.Value, value) {
			t.Fatalf("unexpected value: %#v", pair)
		}
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}

	// Delete all from foo
	if _, err := kv.DeleteTree(prefix, &WriteOptions{Partition: "foo-part"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// List the values in foo
	pairs, _, err = kv.List(prefix, &QueryOptions{Partition: "foo-part"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != 0 {
		t.Fatalf("got %d keys", len(pairs))
	}

	// List the values in default ns
	pairs, _, err = kv.List(prefix, &QueryOptions{Partition: "default"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != 50 {
		t.Fatalf("expected half the original entries")
	}
}

func TestAPI_ClientDeleteCAS_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()

	partition := AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Partition: "foo-part"}
	writeOpts := WriteOptions{Partition: "foo-part"}

	kv := c.KV()

	// Put the key, once in default ns and once in foo ns
	key := testKey()
	value := []byte("foo val")
	p := &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	value = []byte("default val")
	p = &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, nil); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	// Get should work for foo ns
	fooPair, fooMeta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if fooPair == nil {
		t.Fatalf("expected value: %#v", fooPair)
	}
	if fooMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", fooMeta)
	}

	// Get should work for default ns
	defaultPair, defaultMeta, err := kv.Get(key, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if defaultPair == nil {
		t.Fatalf("expected value: %#v", defaultPair)
	}
	if defaultMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", defaultMeta)
	}

	// CAS update with bad index
	p.ModifyIndex = defaultPair.ModifyIndex
	if work, _, err := kv.DeleteCAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if work {
		t.Fatalf("unexpected CAS")
	}

	// CAS update with valid index
	p.ModifyIndex = fooPair.ModifyIndex
	if work, _, err := kv.DeleteCAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("unexpected CAS failure")
	}
}

func TestAPI_ClientCAS_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()

	partition := AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Partition: "foo-part"}
	writeOpts := WriteOptions{Partition: "foo-part"}

	kv := c.KV()

	// Put the key, once in default ns and once in foo ns
	key := testKey()
	value := []byte("foo val")
	p := &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	value = []byte("default val")
	p = &KVPair{Key: key, Value: value}
	if work, _, err := kv.CAS(p, nil); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("CAS failure")
	}

	// Get should work for foo ns
	fooPair, fooMeta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if fooPair == nil {
		t.Fatalf("expected value: %#v", fooPair)
	}
	if fooMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", fooMeta)
	}

	// Get should work for default ns
	defaultPair, defaultMeta, err := kv.Get(key, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if defaultPair == nil {
		t.Fatalf("expected value: %#v", defaultPair)
	}
	if defaultMeta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", defaultMeta)
	}

	// CAS update with bad index
	p.ModifyIndex = defaultPair.ModifyIndex
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if work {
		t.Fatalf("unexpected CAS")
	}

	// CAS update with valid index
	p.ModifyIndex = fooPair.ModifyIndex
	if work, _, err := kv.CAS(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("unexpected CAS failure")
	}
}

func TestAPI_ClientWatchGet_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()

	partition := AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Partition: "foo-part"}
	writeOpts := WriteOptions{Partition: "foo-part"}

	kv := c.KV()

	s.WaitForSerfCheck(t)
	// Get a get without a key
	key := testKey()
	pair, meta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair != nil {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}

	// Put the same key with different values/flags into default and foo namespaces
	value := []byte("foo val")
	doneCh := make(chan error)
	go func() {
		kv := c.KV()

		time.Sleep(100 * time.Millisecond)
		p := &KVPair{Key: key, Flags: 42, Value: value}
		if _, err := kv.Put(p, &writeOpts); err != nil {
			doneCh <- err
			return
		}

		p = &KVPair{Key: key, Flags: 41, Value: []byte("default val")}
		if _, err := kv.Put(p, nil); err != nil {
			doneCh <- err
			return
		}
		doneCh <- nil
	}()

	// Get should work
	queryOpts.WaitIndex = meta.LastIndex
	pair, meta2, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if !bytes.Equal(pair.Value, value) {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if pair.Namespace != "default" {
		t.Fatalf("unexpected ns: %v", pair.Namespace)
	}
	if pair.Flags != 42 {
		t.Fatalf("unexpected value: %#v", pair)
	}
	if meta2.LastIndex <= meta.LastIndex {
		t.Fatalf("unexpected value: %#v", meta2)
	}

	// Block until put finishes to avoid a race between it and deferred s.Stop()
	if err := <-doneCh; err != nil {
		t.Fatalf("goroutine failed with: %v", err.Error())
	}
}

func TestAPI_ClientWatchList_Partitioned(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()

	partition := AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Partition: "foo-part"}
	writeOpts := WriteOptions{Partition: "foo-part"}

	kv := c.KV()

	// Do a get without a key
	prefix := testKey()
	key := path.Join(prefix, testKey())
	pairs, meta, err := kv.List(prefix, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != 0 {
		t.Fatalf("unexpected value: %#v", pairs)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("expected index > 0")
	}

	// Put the same key with different values/flags into default and foo namespaces
	value := []byte("foo val")
	doneCh := make(chan error)
	go func() {
		kv := c.KV()

		time.Sleep(100 * time.Millisecond)
		p := &KVPair{Key: key, Flags: 42, Value: value}
		if _, err := kv.Put(p, &writeOpts); err != nil {
			doneCh <- err
			return
		}

		p = &KVPair{Key: key, Flags: 41, Value: []byte("default val")}
		if _, err := kv.Put(p, nil); err != nil {
			doneCh <- err
			return
		}
		doneCh <- nil
	}()

	// Get should work and only return key in foo ns
	queryOpts.WaitIndex = meta.LastIndex
	pairs, meta2, err := kv.List(prefix, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(pairs) != 1 {
		t.Fatalf("expected value: %#v", pairs)
	}
	if !bytes.Equal(pairs[0].Value, value) {
		t.Fatalf("unexpected value: %#v", pairs)
	}
	if pairs[0].Flags != 42 {
		t.Fatalf("unexpected value: %#v", pairs)
	}
	if meta2.LastIndex <= meta.LastIndex {
		t.Fatalf("unexpected value: %#v", meta2)
	}

	// Block until put finishes to avoid a race between it and deferred s.Stop()
	if err := <-doneCh; err != nil {
		t.Fatalf("goroutine failed with: %v", err.Error())
	}
}

func TestAPI_ClientAcquireRelease_Partitioned(t *testing.T) {
	// TODO(partition): this need to be activated when sessions are partitioned
	t.Skip("this need to be activated when sessions are partitioned")
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	s.WaitForSerfCheck(t)

	ap := c.Partitions()

	partition := AdminPartition{Name: "foo-part"}
	if _, _, err := ap.Create(context.Background(), &partition, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	queryOpts := QueryOptions{Partition: "foo-part"}
	writeOpts := WriteOptions{Partition: "foo-part"}

	session := c.Session()
	kv := c.KV()

	// Make a session in foo ns
	id, _, err := session.CreateNoChecks(nil, &writeOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer session.Destroy(id, &writeOpts)

	// Try to acquire the key in a different (default) ns
	key := testKey()
	value := []byte("test")
	p := &KVPair{Key: key, Value: value, Session: id}
	_, _, err = kv.Acquire(p, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid session") {
		t.Fatalf("err: %v", err)
	}

	// Try to acquire the key in foo ns
	if work, _, err := kv.Acquire(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("Lock failure")
	}

	{
		writeOptsInvalid := WriteOptions{Partition: "foo-bar"}
		// Try to acquire the key in foo ns
		if work, _, err := kv.Acquire(p, &writeOptsInvalid); err == nil {
			t.Fatalf("this should error, lock is not in foo-bar partition")
		} else if work {
			t.Fatalf("Lock failure")
		}
	}

	// Get should work
	pair, meta, err := kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if pair.LockIndex != 1 {
		t.Fatalf("Expected lock: %v", pair)
	}
	if pair.Session != id {
		t.Fatalf("Expected lock: %v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}

	// Release
	if work, _, err := kv.Release(p, &writeOpts); err != nil {
		t.Fatalf("err: %v", err)
	} else if !work {
		t.Fatalf("Release fail")
	}

	// Get should work
	pair, meta, err = kv.Get(key, &queryOpts)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pair == nil {
		t.Fatalf("expected value: %#v", pair)
	}
	if pair.LockIndex != 1 {
		t.Fatalf("Expected lock: %v", pair)
	}
	if pair.Session != "" {
		t.Fatalf("Expected unlock: %v", pair)
	}
	if meta.LastIndex == 0 {
		t.Fatalf("unexpected value: %#v", meta)
	}
}
