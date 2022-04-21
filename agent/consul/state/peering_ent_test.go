//go:build consulent
// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/proto/pbpeering"
)

func insertTestPeeringsPartitioned(t *testing.T, s *Store) {
	t.Helper()

	tx := s.db.WriteTxn(0)
	defer tx.Abort()

	err := tx.Insert(tablePeering, &pbpeering.Peering{
		Name:        "foo",
		Partition:   "default",
		ID:          "9e650110-ac74-4c5a-a6a8-9348b2bed4e9",
		State:       pbpeering.PeeringState_INITIAL,
		CreateIndex: 1,
		ModifyIndex: 1,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePeering, &pbpeering.Peering{
		Name:        "bar",
		Partition:   "default",
		ID:          "5ebcff30-5509-4858-8142-a8e580f1863f",
		State:       pbpeering.PeeringState_FAILING,
		CreateIndex: 2,
		ModifyIndex: 2,
	})
	require.NoError(t, err)

	entMeta := structs.DefaultEnterpriseMetaInDefaultPartition()
	err = tx.Insert(tableIndex, &IndexEntry{
		Key:   partitionedIndexEntryName(tablePeering, entMeta.PartitionOrDefault()),
		Value: 2,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePeering, &pbpeering.Peering{
		Name:        "foo",
		Partition:   "part1",
		ID:          "224daf91-c295-4a5f-ac09-5ceccc516f2e",
		State:       pbpeering.PeeringState_FAILING,
		CreateIndex: 3,
		ModifyIndex: 3,
	})
	require.NoError(t, err)

	err = tx.Insert(tableIndex, &IndexEntry{
		Key:   partitionedIndexEntryName(tablePeering, "part1"),
		Value: 3,
	})
	require.NoError(t, err)

	err = tx.Insert(tableIndex, &IndexEntry{
		Key:   tablePeering,
		Value: 3,
	})
	require.NoError(t, err)

	require.NoError(t, tx.Commit())
}

func insertTestPeeringTrustBundlesPartitioned(t *testing.T, s *Store) {
	t.Helper()

	tx := s.db.WriteTxn(0)
	defer tx.Abort()

	err := tx.Insert(tablePeeringTrustBundles, &pbpeering.PeeringTrustBundle{
		TrustDomain: "foo.com",
		PeerName:    "foo",
		Partition:   "default",
		RootPEMs:    []string{"foo certificate bundle"},
		CreateIndex: 1,
		ModifyIndex: 1,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePeeringTrustBundles, &pbpeering.PeeringTrustBundle{
		TrustDomain: "bar.com",
		PeerName:    "bar",
		Partition:   "default",
		RootPEMs:    []string{"bar certificate bundle"},
		CreateIndex: 2,
		ModifyIndex: 2,
	})
	require.NoError(t, err)

	entMeta := structs.DefaultEnterpriseMetaInDefaultPartition()
	err = tx.Insert(tableIndex, &IndexEntry{
		Key:   partitionedIndexEntryName(tablePeeringTrustBundles, entMeta.PartitionOrDefault()),
		Value: 2,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePeeringTrustBundles, &pbpeering.PeeringTrustBundle{
		TrustDomain: "foo.com",
		PeerName:    "foo",
		Partition:   "part1",
		RootPEMs:    []string{"foo (part1) certificate bundle"},
		CreateIndex: 3,
		ModifyIndex: 3,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePeeringTrustBundles, &pbpeering.PeeringTrustBundle{
		TrustDomain: "bar.com",
		PeerName:    "bar",
		Partition:   "part1",
		RootPEMs:    []string{"bar (part1) certificate bundle"},
		CreateIndex: 4,
		ModifyIndex: 4,
	})
	require.NoError(t, err)

	err = tx.Insert(tableIndex, &IndexEntry{
		Key:   partitionedIndexEntryName(tablePeeringTrustBundles, "part1"),
		Value: 4,
	})
	require.NoError(t, err)

	err = tx.Insert(tableIndex, &IndexEntry{
		Key:   tablePeeringTrustBundles,
		Value: 4,
	})
	require.NoError(t, err)

	require.NoError(t, tx.Commit())
}

func TestStateStore_PeeringRead_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringsPartitioned(t, s)

	type testcase struct {
		name   string
		query  Query
		expect *pbpeering.Peering
	}
	run := func(t *testing.T, tc testcase) {
		_, peering, err := s.PeeringRead(nil, tc.query)
		require.NoError(t, err)
		require.Equal(t, tc.expect, peering)
	}
	tcs := []testcase{
		{
			name: "get foo from default partition",
			query: Query{
				Value: "foo",
			},
			expect: &pbpeering.Peering{
				Name:        "foo",
				Partition:   "default",
				ID:          "9e650110-ac74-4c5a-a6a8-9348b2bed4e9",
				State:       pbpeering.PeeringState_INITIAL,
				CreateIndex: 1,
				ModifyIndex: 1,
			},
		},
		{
			name: "get foo from part1",
			query: Query{
				Value: "foo",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1",
				},
			},
			expect: &pbpeering.Peering{
				Name:        "foo",
				Partition:   "part1",
				ID:          "224daf91-c295-4a5f-ac09-5ceccc516f2e",
				State:       pbpeering.PeeringState_FAILING,
				CreateIndex: 3,
				ModifyIndex: 3,
			},
		},
		{
			name: "get non-existent bar from part1",
			query: Query{
				Value: "bar",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1",
				},
			},
			expect: nil,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStore_Peering_Watch_Partitioned(t *testing.T) {
	s := NewStateStore(nil)

	var lastIdx uint64
	lastIdx++

	// Set up an initial write so the radix tree can watch on "default/"
	// otherwise the first watch will be on the root node and fire regardless
	// of partition.
	err := s.PeeringWrite(lastIdx, &pbpeering.Peering{
		Name:      "initial",
		Partition: "default",
	})
	require.NoError(t, err)

	newWatch := func(t *testing.T, q Query) memdb.WatchSet {
		t.Helper()
		// set up a watch
		ws := memdb.NewWatchSet()

		_, _, err := s.PeeringRead(ws, q)
		require.NoError(t, err)

		return ws
	}

	// NOTE: To minimize shared state leading to subtle bugs,
	// use a unique Peering name for each subtest.
	// Check that each subtest passes independently.

	t.Run("insert respects partition", func(t *testing.T) {
		// set up a watch for peering bar in default partition
		ws := newWatch(t, Query{Value: "foo"})

		// insert foo peering in part1 shouldn't fire watch
		lastIdx++
		err := s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "foo",
			Partition: "part1",
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// insert foo peering in default should fire watch
		lastIdx++
		err = s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "foo",
			Partition: "default",
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	t.Run("update respects partition", func(t *testing.T) {
		// initial insert
		lastIdx++
		err := s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "bar",
			Partition: "default",
		})
		require.NoError(t, err)
		lastIdx++
		err = s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "bar",
			Partition: "part1",
		})
		require.NoError(t, err)

		// watch for bar peering in part1
		q := Query{Value: "bar", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}
		ws := newWatch(t, q)

		// update in default doesn't fire watch
		lastIdx++
		err = s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "bar",
			Partition: "default",
			State:     pbpeering.PeeringState_FAILING,
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// update in part1 fires watch
		err = s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "bar",
			Partition: "part1",
			State:     pbpeering.PeeringState_FAILING,
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	t.Run("delete respects partition", func(t *testing.T) {
		// initial insert
		lastIdx++
		err := s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "baz",
			Partition: "default",
		})
		require.NoError(t, err)
		lastIdx++
		err = s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "baz",
			Partition: "part1",
		})
		require.NoError(t, err)

		q := Query{Value: "baz", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}
		ws := newWatch(t, q)

		// delete in default partition doesn't fire watch
		lastIdx++
		err = s.PeeringDelete(lastIdx, Query{Value: "foo"})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// delete in part1 partition fires watch
		lastIdx++
		err = s.PeeringDelete(lastIdx, Query{
			Value: "baz",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "part1",
			},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})
}

func TestStore_PeeringList_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringsPartitioned(t, s)

	type testCase struct {
		name      string
		partition string
		expect    []*pbpeering.Peering
		idx       uint64
	}

	run := func(t *testing.T, tc testCase) {
		idx, got, err := s.PeeringList(nil, acl.EnterpriseMeta{
			Partition: tc.partition,
		})
		require.NoError(t, err)
		require.Equal(t, tc.expect, got)
		require.Equal(t, tc.idx, idx)
	}

	tt := []testCase{
		{
			name:      "empty gets defaulted",
			partition: "",
			expect: []*pbpeering.Peering{
				{
					Name:        "bar",
					Partition:   "default",
					ID:          "5ebcff30-5509-4858-8142-a8e580f1863f",
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 2,
					ModifyIndex: 2,
				},
				{
					Name:        "foo",
					Partition:   "default",
					ID:          "9e650110-ac74-4c5a-a6a8-9348b2bed4e9",
					State:       pbpeering.PeeringState_INITIAL,
					CreateIndex: 1,
					ModifyIndex: 1,
				},
			},
			idx: 2,
		},
		{
			name:      "default",
			partition: "default",
			expect: []*pbpeering.Peering{
				{
					Name:        "bar",
					Partition:   "default",
					ID:          "5ebcff30-5509-4858-8142-a8e580f1863f",
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 2,
					ModifyIndex: 2,
				},
				{
					Name:        "foo",
					Partition:   "default",
					ID:          "9e650110-ac74-4c5a-a6a8-9348b2bed4e9",
					State:       pbpeering.PeeringState_INITIAL,
					CreateIndex: 1,
					ModifyIndex: 1,
				},
			},
			idx: 2,
		},
		{
			name:      "part1",
			partition: "part1",
			expect: []*pbpeering.Peering{
				{
					Name:        "foo",
					Partition:   "part1",
					ID:          "224daf91-c295-4a5f-ac09-5ceccc516f2e",
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
			idx: 3,
		},
		{
			name:      "wildcard",
			partition: structs.WildcardSpecifier,
			expect: []*pbpeering.Peering{
				{
					Name:        "foo",
					Partition:   "part1",
					ID:          "224daf91-c295-4a5f-ac09-5ceccc516f2e",
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 3,
					ModifyIndex: 3,
				},
				{
					Name:        "bar",
					Partition:   "default",
					ID:          "5ebcff30-5509-4858-8142-a8e580f1863f",
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 2,
					ModifyIndex: 2,
				},
				{
					Name:        "foo",
					Partition:   "default",
					ID:          "9e650110-ac74-4c5a-a6a8-9348b2bed4e9",
					State:       pbpeering.PeeringState_INITIAL,
					CreateIndex: 1,
					ModifyIndex: 1,
				},
			},
			idx: 3,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStore_PeeringList_Watch_Partitioned(t *testing.T) {
	s := NewStateStore(nil)

	var lastIdx uint64
	lastIdx++ // start on 1

	// Set up an initial write so the radix tree can watch on "default/" and "part1/"
	// otherwise the first watch will be on the root node and fire regardless
	// of partition.
	lastIdx++
	require.NoError(t, s.PeeringWrite(lastIdx, &pbpeering.Peering{
		Name:      "initial",
		Partition: "default",
	}))
	lastIdx++
	require.NoError(t, s.PeeringWrite(lastIdx, &pbpeering.Peering{
		Name:      "initial",
		Partition: "part1",
	}))

	newWatch := func(t *testing.T, entMeta acl.EnterpriseMeta) memdb.WatchSet {
		t.Helper()
		// set up a watch
		ws := memdb.NewWatchSet()

		_, _, err := s.PeeringList(ws, entMeta)
		require.NoError(t, err)

		return ws
	}

	t.Run("insert respects partition", func(t *testing.T) {
		ws := newWatch(t, acl.EnterpriseMeta{Partition: "part1"})

		lastIdx++
		// insert in default doesn't fire watch
		err := s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "bar",
			Partition: "default",
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		lastIdx++
		// insert in part1 fires watch
		err = s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "bar",
			Partition: "part1",
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	t.Run("update respects partition", func(t *testing.T) {
		ws := newWatch(t, acl.EnterpriseMeta{Partition: "part1"})

		// update in default doesn't fire watch
		lastIdx++
		err := s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "foo",
			Partition: "default",
			State:     pbpeering.PeeringState_FAILING,
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// update in part1 fires watch
		lastIdx++
		err = s.PeeringWrite(lastIdx, &pbpeering.Peering{
			Name:      "foo",
			Partition: "part1",
			State:     pbpeering.PeeringState_FAILING,
		})
		require.NoError(t, err)
		// updates wake up the list
		require.True(t, watchFired(ws))
	})

	t.Run("delete respects partition", func(t *testing.T) {
		ws := newWatch(t, acl.EnterpriseMeta{Partition: "part1"})

		// delete in default partition doesn't fire watch
		err := s.PeeringDelete(lastIdx, Query{
			Value:          "initial",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "default"},
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// deletes in part1 fires watch
		err = s.PeeringDelete(lastIdx, Query{
			Value:          "initial",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})
}

func TestStore_PeeringWrite_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringsPartitioned(t, s)
	type testcase struct {
		name  string
		input *pbpeering.Peering
	}
	run := func(t *testing.T, tc testcase) {
		require.NoError(t, s.PeeringWrite(10, tc.input))

		q := Query{
			Value:          tc.input.Name,
			EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(tc.input.Partition),
		}
		_, p, err := s.PeeringRead(nil, q)
		require.NoError(t, err)
		require.NotNil(t, p)
		if tc.input.State == 0 {
			require.Equal(t, pbpeering.PeeringState_INITIAL, p.State)
		}
		require.Equal(t, tc.input.Name, p.Name)
	}
	tcs := []testcase{
		{
			name: "create baz in default",
			input: &pbpeering.Peering{
				Name:      "baz",
				Partition: "default",
			},
		},
		{
			name: "update foo in part1",
			input: &pbpeering.Peering{
				Name:      "foo",
				Partition: "part1",
				State:     pbpeering.PeeringState_FAILING,
			},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStore_PeeringDelete_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringsPartitioned(t, s)

	q := Query{Value: "foo"}

	require.NoError(t, s.PeeringDelete(10, q))

	_, p, err := s.PeeringRead(nil, q)
	require.NoError(t, err)
	require.Nil(t, p)

	// Check foo in part1 is not deleted.
	q2 := Query{Value: "foo", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}

	_, p, err = s.PeeringRead(nil, q2)
	require.NoError(t, err)
	require.NotNil(t, p)
}

func TestStore_PeeringTrustBundleRead_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringTrustBundlesPartitioned(t, s)

	type testcase struct {
		name   string
		query  Query
		expect *pbpeering.PeeringTrustBundle
	}
	run := func(t *testing.T, tc testcase) {
		_, ptb, err := s.PeeringTrustBundleRead(nil, tc.query)
		require.NoError(t, err)
		require.Equal(t, tc.expect, ptb)
	}
	tcs := []testcase{
		{
			name: "get foo from default partition",
			query: Query{
				Value: "foo",
			},
			expect: &pbpeering.PeeringTrustBundle{
				TrustDomain: "foo.com",
				PeerName:    "foo",
				Partition:   "default",
				RootPEMs:    []string{"foo certificate bundle"},
				CreateIndex: 1,
				ModifyIndex: 1,
			},
		},
		{
			name: "get foo from part1",
			query: Query{
				Value: "foo",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1",
				},
			},
			expect: &pbpeering.PeeringTrustBundle{
				TrustDomain: "foo.com",
				PeerName:    "foo",
				Partition:   "part1",
				RootPEMs:    []string{"foo (part1) certificate bundle"},
				CreateIndex: 3,
				ModifyIndex: 3,
			},
		},
		{
			name: "get non-existent baz from part1",
			query: Query{
				Value: "baz",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1",
				},
			},
			expect: nil,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStore_PeeringTrustBundle_Watch_Partitioned(t *testing.T) {
	s := NewStateStore(nil)

	var lastIdx uint64
	lastIdx++

	// Set up an initial write so the radix tree can watch on "default/"
	// otherwise the first watch will be on the root node and fire regardless
	// of partition.
	err := s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
		TrustDomain: "initial.com",
		PeerName:    "initial",
		Partition:   "default",
		RootPEMs:    []string{"initial certificate bundle"},
	})
	require.NoError(t, err)

	newWatch := func(t *testing.T, q Query) memdb.WatchSet {
		t.Helper()
		// set up a watch
		ws := memdb.NewWatchSet()

		_, _, err := s.PeeringTrustBundleRead(ws, q)
		require.NoError(t, err)

		return ws
	}

	// NOTE: To minimize shared state leading to subtle bugs,
	// use a unique trust domain for each subtest.
	// Check that each subtest passes independently.

	t.Run("insert respects partition", func(t *testing.T) {
		// set up a watch for foo's trust bundle in default partition
		ws := newWatch(t, Query{Value: "foo"})

		// inserting foo's trust bundle in part1 shouldn't fire watch
		lastIdx++
		err := s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "foo.com",
			PeerName:    "foo",
			Partition:   "part1",
			RootPEMs:    []string{"foo (part1) certificate bundle"},
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// inserting foo's trust bundle in default should fire watch
		lastIdx++
		err = s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "foo.com",
			PeerName:    "foo",
			Partition:   "default",
			RootPEMs:    []string{"foo certificate bundle - updated"},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	t.Run("update respects partition", func(t *testing.T) {
		// initial insert
		lastIdx++
		err := s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "bar.com",
			PeerName:    "bar",
			Partition:   "default",
			RootPEMs:    []string{"bar certificate bundle"},
		})
		require.NoError(t, err)
		lastIdx++
		err = s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "bar.com",
			PeerName:    "bar",
			Partition:   "part1",
			RootPEMs:    []string{"bar (part1) certificate bundle"},
		})
		require.NoError(t, err)

		// watch for bar trust bundle in part1
		q := Query{Value: "bar", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}
		ws := newWatch(t, q)

		// update in default doesn't fire watch
		lastIdx++
		err = s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "bar.com",
			PeerName:    "bar",
			Partition:   "default",
			RootPEMs:    []string{"bar certificate bundle - updated"},
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// update in part1 fires watch
		err = s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "bar.com",
			PeerName:    "bar",
			Partition:   "part1",
			RootPEMs:    []string{"bar (part1) certificate bundle - updated"},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	t.Run("delete respects partition", func(t *testing.T) {
		// initial insert
		lastIdx++
		err := s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "baz.com",
			PeerName:    "baz",
			Partition:   "default",
			RootPEMs:    []string{"baz certificate bundle"},
		})
		require.NoError(t, err)
		lastIdx++
		err = s.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
			TrustDomain: "baz.com",
			PeerName:    "baz",
			Partition:   "part1",
			RootPEMs:    []string{"baz (part1) certificate bundle"},
		})
		require.NoError(t, err)

		q := Query{Value: "baz", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}
		ws := newWatch(t, q)

		// delete in default partition doesn't fire watch
		lastIdx++
		err = s.PeeringTrustBundleDelete(lastIdx, Query{Value: "baz"})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// delete in part1 partition fires watch
		lastIdx++
		err = s.PeeringTrustBundleDelete(lastIdx, Query{
			Value: "baz",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "part1",
			},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})
}

func TestStore_PeeringTrustBundleWrite_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringTrustBundlesPartitioned(t, s)
	type testcase struct {
		name  string
		input *pbpeering.PeeringTrustBundle
	}
	run := func(t *testing.T, tc testcase) {
		require.NoError(t, s.PeeringTrustBundleWrite(10, tc.input))

		q := Query{
			Value:          tc.input.PeerName,
			EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(tc.input.Partition),
		}
		_, ptb, err := s.PeeringTrustBundleRead(nil, q)
		require.NoError(t, err)
		require.NotNil(t, ptb)
		require.Equal(t, tc.input.TrustDomain, ptb.TrustDomain)
		require.Equal(t, tc.input.PeerName, ptb.PeerName)
		require.Equal(t, tc.input.RootPEMs, ptb.RootPEMs)
	}
	tcs := []testcase{
		{
			name: "create baz in default",
			input: &pbpeering.PeeringTrustBundle{
				TrustDomain: "baz.com",
				PeerName:    "baz",
				Partition:   "default",
				RootPEMs:    []string{"bar certificate bundle"},
			},
		},
		{
			name: "update foo in part1",
			input: &pbpeering.PeeringTrustBundle{
				TrustDomain: "foo.com",
				PeerName:    "foo",
				Partition:   "part1",
				RootPEMs:    []string{"foo (part1) certificate bundle - updated"},
			},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStore_PeeringTrustBundleDelete_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringTrustBundlesPartitioned(t, s)

	q := Query{Value: "foo"}

	require.NoError(t, s.PeeringTrustBundleDelete(10, q))

	_, p, err := s.PeeringTrustBundleRead(nil, q)
	require.NoError(t, err)
	require.Nil(t, p)

	// Check foo in part1 is not deleted.
	q2 := Query{Value: "foo", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}

	_, p, err = s.PeeringTrustBundleRead(nil, q2)
	require.NoError(t, err)
	require.NotNil(t, p)
}

func TestStateStore_ExportedServicesForPeer_Enterprise(t *testing.T) {
	s := NewStateStore(nil)

	var lastIdx uint64

	lastIdx++
	err := s.PeeringWrite(lastIdx, &pbpeering.Peering{
		Name:      "my-peering",
		Partition: "ap1",
	})
	require.NoError(t, err)

	q := Query{Value: "my-peering", EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition("ap1")}
	_, p, err := s.PeeringRead(nil, q)
	require.NoError(t, err)
	require.NotNil(t, p)

	id := p.ID

	ws := memdb.NewWatchSet()

	runStep(t, "no exported services", func(t *testing.T) {
		idx, exported, err := s.ExportedServicesForPeer(ws, id)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Empty(t, exported)
	})

	runStep(t, "config entry with exact service names", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: "ap1"}))

		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name:      "mysql",
					Namespace: "db",
					Consumers: []structs.ServiceConsumer{
						{
							PeerName: "my-peering",
						},
					},
				},
				{
					Name:      "redis",
					Namespace: "cache",
					Consumers: []structs.ServiceConsumer{
						{
							PeerName: "my-peering",
						},
					},
				},
				{
					Name:      "mongo",
					Namespace: "db",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "ap2",
						},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
		}
		lastIdx++
		err = s.EnsureConfigEntry(lastIdx, entry)
		require.NoError(t, err)

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := []structs.ServiceName{
			{
				Name:           "redis",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "cache"),
			},
			{
				Name:           "mysql",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "db"),
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.ElementsMatch(t, expect, got)
	})

	financeMeta := acl.NewEnterpriseMetaWithPartition("ap1", "finance")
	apiMeta := acl.NewEnterpriseMetaWithPartition("ap1", "api")

	runStep(t, "config entry with wildcard service name picks up service in namespace", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.EnsureNode(lastIdx, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "ap1"}))

		// Service in different namespace to ignore
		lastIdx++
		web := structs.NodeService{ID: "web", Service: "web", Port: 6000, EnterpriseMeta: apiMeta}
		require.NoError(t, s.EnsureService(lastIdx, "foo", &web))

		// Gateway service to ignore
		lastIdx++
		mgw := structs.NodeService{Kind: structs.ServiceKindMeshGateway, ID: "mgw", Service: "mgw", Port: 443, EnterpriseMeta: financeMeta}
		require.NoError(t, s.EnsureService(lastIdx, "foo", &mgw))

		lastIdx++
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{ID: "billing", Service: "billing", Port: 5000, EnterpriseMeta: financeMeta}))

		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name:      "*",
					Namespace: "finance",
					Consumers: []structs.ServiceConsumer{
						{
							PeerName: "my-peering",
						},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
		}
		lastIdx++
		err = s.EnsureConfigEntry(lastIdx, entry)
		require.NoError(t, err)

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := []structs.ServiceName{
			{
				Name:           "billing",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Equal(t, expect, got)
	})

	runStep(t, "config entry with wildcard service names picks up new registrations", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{ID: "payments", Service: "payments", Port: 5000, EnterpriseMeta: financeMeta}))

		lastIdx++
		proxy := structs.NodeService{
			Kind:           structs.ServiceKindConnectProxy,
			ID:             "payments-proxy",
			Service:        "payments-proxy",
			Port:           5000,
			EnterpriseMeta: financeMeta,
		}
		require.NoError(t, s.EnsureService(lastIdx, "foo", &proxy))

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := []structs.ServiceName{
			{
				Name:           "billing",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
			{
				Name:           "payments",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
			{
				Name:           "payments-proxy",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.ElementsMatch(t, expect, got)
	})

	runStep(t, "config entry with wildcard service names picks up service deletions", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.DeleteService(lastIdx, "foo", "billing", &financeMeta, ""))

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := []structs.ServiceName{
			{
				Name:           "payments",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
			{
				Name:           "payments-proxy",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.ElementsMatch(t, expect, got)
	})

	runStep(t, "config entry with wildcard namespaces discovers across all namespaces", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.EnsureNode(lastIdx, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "ap1"}))

		// Service in different namespace to pick up
		lastIdx++
		web := structs.NodeService{ID: "web", Service: "web", Port: 6000, EnterpriseMeta: apiMeta}
		require.NoError(t, s.EnsureService(lastIdx, "foo", &web))

		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name:      "*",
					Namespace: "*",
					Consumers: []structs.ServiceConsumer{
						{
							PeerName: "my-peering",
						},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
		}
		lastIdx++
		err = s.EnsureConfigEntry(lastIdx, entry)
		require.NoError(t, err)

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := []structs.ServiceName{
			{
				Name:           "web",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "api"),
			},
			{
				Name:           "payments",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
			{
				Name:           "payments-proxy",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "finance"),
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.ElementsMatch(t, expect, got)
	})

	runStep(t, "deleting the config entry clears exported services", func(t *testing.T) {
		require.NoError(t, s.DeleteConfigEntry(lastIdx, structs.ExportedServices, "ap1", structs.NodeEnterpriseMetaInPartition("ap1")))
		idx, exported, err := s.ExportedServicesForPeer(ws, id)
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Empty(t, exported)
	})
}
