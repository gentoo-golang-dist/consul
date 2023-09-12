//go:build consulent
// +build consulent

package state

import (
	"testing"
	"time"

	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/proto/private/prototest"
	"github.com/hashicorp/consul/sdk/testutil"
)

const (
	testPart1FooPeerID = "4b487c2b-155d-4488-8a1f-35d858a054f0"
)

func insertTestPeeringsPartitioned(t *testing.T, s *Store) {
	t.Helper()

	tx := s.db.WriteTxn(0)
	defer tx.Abort()

	err := tx.Insert(tablePeering, &pbpeering.Peering{
		Name:        "foo",
		Partition:   "default",
		ID:          testFooPeerID,
		State:       pbpeering.PeeringState_PENDING,
		CreateIndex: 1,
		ModifyIndex: 1,
	})
	require.NoError(t, err)

	err = tx.Insert(tablePeering, &pbpeering.Peering{
		Name:        "bar",
		Partition:   "default",
		ID:          testBarPeerID,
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
		ID:          testPart1FooPeerID,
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

func testIndexerTablePeering() map[string]indexerTestCase {
	id := "432feb2f-5476-4ae2-b33c-e43640ca0e86"
	encodedID := []byte{0x43, 0x2f, 0xeb, 0x2f, 0x54, 0x76, 0x4a, 0xe2, 0xb3, 0x3c, 0xe4, 0x36, 0x40, 0xca, 0xe, 0x86}

	obj := &pbpeering.Peering{
		Name:      "TheName",
		Partition: "PartItioN",
		ID:        id,
		DeletedAt: timestamppb.New(time.Now()),
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source:   "432feb2f-5476-4ae2-b33c-e43640ca0e86",
				expected: encodedID,
			},
			write: indexValue{
				source:   obj,
				expected: encodedID,
			},
		},
		indexName: {
			read: indexValue{
				source: Query{
					Value:          "TheNAME",
					EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("pArTition"),
				},
				expected: []byte("partition\x00thename\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("partition\x00thename\x00"),
			},
			prefix: []indexValue{
				{
					source:   *structs.DefaultEnterpriseMetaInPartition("pArTition"),
					expected: []byte("partition\x00"),
				},
			},
		},
		indexDeleted: {
			read: indexValue{
				source: BoolQuery{
					Value:          true,
					EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("partITION"),
				},
				expected: []byte("\x01"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("\x01"),
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: BoolQuery{
							Value:          false,
							EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("partITION"),
						},
						expected: []byte("\x00"),
					},
					write: indexValue{
						source: &pbpeering.Peering{
							Name:      "TheName",
							Partition: "PartItioN",
						},
						expected: []byte("\x00"),
					},
				},
			},
		},
	}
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
		prototest.AssertDeepEqual(t, tc.expect, peering)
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
				ID:          testFooPeerID,
				State:       pbpeering.PeeringState_PENDING,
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
				ID:          testPart1FooPeerID,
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
	err := s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        testUUID(),
			Name:      "initial",
			Partition: "default",
		},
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

	testutil.RunStep(t, "insert respects partition", func(t *testing.T) {
		// set up a watch for peering bar in default partition
		ws := newWatch(t, Query{Value: "foo"})

		// insert foo peering in part1 shouldn't fire watch
		lastIdx++
		err := s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testPart1FooPeerID,
				Name:      "foo",
				Partition: "part1",
			},
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// insert foo peering in default should fire watch
		lastIdx++
		err = s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testFooPeerID,
				Name:      "foo",
				Partition: "default",
			},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	testutil.RunStep(t, "update respects partition", func(t *testing.T) {
		// watch for foo peering in part1
		q := Query{Value: "foo", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}
		ws := newWatch(t, q)

		// update in default doesn't fire watch
		lastIdx++
		err = s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testFooPeerID,
				Name:      "foo",
				Partition: "default",
				State:     pbpeering.PeeringState_DELETING,
				DeletedAt: timestamppb.New(time.Now()),
			},
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// update in part1 fires watch
		err = s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testPart1FooPeerID,
				Name:      "foo",
				Partition: "part1",
				State:     pbpeering.PeeringState_DELETING,
				DeletedAt: timestamppb.New(time.Now()),
			},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	testutil.RunStep(t, "delete respects partition", func(t *testing.T) {
		q := Query{Value: "foo", EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"}}
		ws := newWatch(t, q)

		// delete in default partition doesn't fire watch
		lastIdx++
		err = s.PeeringDelete(lastIdx, Query{Value: "foo"})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// delete in part1 partition fires watch
		lastIdx++
		err = s.PeeringDelete(lastIdx, Query{
			Value: "foo",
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
		require.Equal(t, tc.idx, idx)
		prototest.AssertDeepEqual(t, tc.expect, got)
	}

	tt := []testCase{
		{
			name:      "empty gets defaulted",
			partition: "",
			expect: []*pbpeering.Peering{
				{
					Name:        "bar",
					Partition:   "default",
					ID:          testBarPeerID,
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 2,
					ModifyIndex: 2,
				},
				{
					Name:        "foo",
					Partition:   "default",
					ID:          testFooPeerID,
					State:       pbpeering.PeeringState_PENDING,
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
					ID:          testBarPeerID,
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 2,
					ModifyIndex: 2,
				},
				{
					Name:        "foo",
					Partition:   "default",
					ID:          testFooPeerID,
					State:       pbpeering.PeeringState_PENDING,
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
					ID:          testPart1FooPeerID,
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
					ID:          testPart1FooPeerID,
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 3,
					ModifyIndex: 3,
				},
				{
					Name:        "bar",
					Partition:   "default",
					ID:          testBarPeerID,
					State:       pbpeering.PeeringState_FAILING,
					CreateIndex: 2,
					ModifyIndex: 2,
				},
				{
					Name:        "foo",
					Partition:   "default",
					ID:          testFooPeerID,
					State:       pbpeering.PeeringState_PENDING,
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
	require.NoError(t, s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        testUUID(),
			Name:      "initial",
			Partition: "default",
		},
	}))
	lastIdx++
	require.NoError(t, s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        testUUID(),
			Name:      "initial",
			Partition: "part1",
		},
	}))

	newWatch := func(t *testing.T, entMeta acl.EnterpriseMeta) memdb.WatchSet {
		t.Helper()
		// set up a watch
		ws := memdb.NewWatchSet()

		_, _, err := s.PeeringList(ws, entMeta)
		require.NoError(t, err)

		return ws
	}

	testutil.RunStep(t, "insert respects partition", func(t *testing.T) {
		ws := newWatch(t, acl.EnterpriseMeta{Partition: "part1"})

		lastIdx++
		// insert in default doesn't fire watch
		err := s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testFooPeerID,
				Name:      "foo",
				Partition: "default",
			},
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		lastIdx++
		// insert in part1 fires watch
		err = s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testPart1FooPeerID,
				Name:      "foo",
				Partition: "part1",
			},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})

	testutil.RunStep(t, "update respects partition", func(t *testing.T) {
		ws := newWatch(t, acl.EnterpriseMeta{Partition: "part1"})

		// update in default doesn't fire watch
		lastIdx++
		require.NoError(t, s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testFooPeerID,
				Name:      "foo",
				Partition: "default",
				State:     pbpeering.PeeringState_DELETING,
				DeletedAt: timestamppb.New(time.Now()),
			},
		}))

		// update in part1 fires watch
		lastIdx++
		require.NoError(t, s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
			Peering: &pbpeering.Peering{
				ID:        testPart1FooPeerID,
				Name:      "foo",
				Partition: "part1",
				State:     pbpeering.PeeringState_DELETING,
				DeletedAt: timestamppb.New(time.Now()),
			},
		}))

		require.True(t, watchFired(ws))
	})

	testutil.RunStep(t, "delete respects partition", func(t *testing.T) {
		ws := newWatch(t, acl.EnterpriseMeta{Partition: "part1"})

		// delete in default partition doesn't fire watch
		lastIdx++
		err := s.PeeringDelete(lastIdx, Query{
			Value:          "foo",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "default"},
		})
		require.NoError(t, err)
		require.False(t, watchFired(ws))

		// deletes in part1 fires watch
		lastIdx++
		err = s.PeeringDelete(lastIdx, Query{
			Value:          "foo",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"},
		})
		require.NoError(t, err)
		require.True(t, watchFired(ws))
	})
}

func TestStore_PeeringWrite_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	type testcase struct {
		name  string
		input *pbpeering.Peering
	}
	run := func(t *testing.T, tc testcase) {
		require.NoError(t, s.PeeringWrite(10, &pbpeering.PeeringWriteRequest{
			Peering: tc.input,
		}))

		q := Query{
			Value:          tc.input.Name,
			EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(tc.input.Partition),
		}
		_, p, err := s.PeeringRead(nil, q)
		require.NoError(t, err)
		require.NotNil(t, p)
		require.Equal(t, tc.input.State, p.State)
		require.Equal(t, tc.input.Name, p.Name)
	}
	tcs := []testcase{
		{
			name: "create baz in default",
			input: &pbpeering.Peering{
				ID:        testBarPeerID,
				Name:      "baz",
				Partition: "default",
				State:     pbpeering.PeeringState_PENDING,
			},
		},
		{
			name: "update foo in part1",
			input: &pbpeering.Peering{
				ID:        testPart1FooPeerID,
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

	// Mark for deletion then delete "foo"
	require.NoError(t, s.PeeringWrite(9, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        testFooPeerID,
			Name:      "foo",
			State:     pbpeering.PeeringState_DELETING,
			DeletedAt: timestamppb.New(time.Now()),
		},
	}))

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

func TestStore_PeeringTrustBundleList_Partitioned(t *testing.T) {
	s := NewStateStore(nil)
	insertTestPeeringTrustBundlesPartitioned(t, s)

	type testcase struct {
		name    string
		entMeta acl.EnterpriseMeta
		expect  []*pbpeering.PeeringTrustBundle
	}
	run := func(t *testing.T, tc testcase) {
		_, bundles, err := s.PeeringTrustBundleList(nil, tc.entMeta)
		require.NoError(t, err)
		prototest.AssertDeepEqual(t, tc.expect, bundles)
	}
	tcs := []testcase{
		{
			name:    "get two from default partition",
			entMeta: acl.EnterpriseMeta{Partition: "default"},
			expect: []*pbpeering.PeeringTrustBundle{
				{
					TrustDomain: "bar.com",
					PeerName:    "bar",
					Partition:   "default",
					RootPEMs:    []string{"bar certificate bundle"},
					CreateIndex: 2,
					ModifyIndex: 2,
				},
				{
					TrustDomain: "foo.com",
					PeerName:    "foo",
					Partition:   "default",
					RootPEMs:    []string{"foo certificate bundle"},
					CreateIndex: 1,
					ModifyIndex: 1,
				},
			},
		},
		{
			name:    "get two from part1",
			entMeta: acl.EnterpriseMeta{Partition: "part1"},
			expect: []*pbpeering.PeeringTrustBundle{
				{
					TrustDomain: "bar.com",
					PeerName:    "bar",
					Partition:   "part1",
					RootPEMs:    []string{"bar (part1) certificate bundle"},
					CreateIndex: 4,
					ModifyIndex: 4,
				},
				{
					TrustDomain: "foo.com",
					PeerName:    "foo",
					Partition:   "part1",
					RootPEMs:    []string{"foo (part1) certificate bundle"},
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
		},
		{
			name:    "get non-existent list from part2",
			entMeta: acl.EnterpriseMeta{Partition: "part2"},
			expect:  nil,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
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
		prototest.AssertDeepEqual(t, tc.expect, ptb)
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
	lastIdx = insertDummyPeeringsInPartitions(t, s, lastIdx)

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

	_ = insertDummyPeeringsInPartitions(t, s, 1)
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

	peerID := testUUID()

	var lastIdx uint64

	ca := &structs.CAConfiguration{
		Provider:  "consul",
		ClusterID: connect.TestClusterID,
	}
	lastIdx++
	require.NoError(t, s.CASetConfig(lastIdx, ca))

	lastIdx++
	require.NoError(t, s.PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        peerID,
			Name:      "my-peering",
			Partition: "ap1",
		},
	}))

	_, p, err := s.PeeringRead(nil, Query{
		Value:          "my-peering",
		EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition("ap1"),
	})
	require.NoError(t, err)
	require.NotNil(t, p)

	id := p.ID

	newSN := func(ap, ns, name string) structs.ServiceName {
		entMeta := acl.NewEnterpriseMetaWithPartition(ap, ns)
		return structs.NewServiceName(name, &entMeta)
	}

	ws := memdb.NewWatchSet()

	ensureConfigEntry := func(t *testing.T, entry structs.ConfigEntry) {
		t.Helper()
		require.NoError(t, entry.Normalize())
		require.NoError(t, entry.Validate())

		lastIdx++
		require.NoError(t, s.EnsureConfigEntry(lastIdx, entry))
	}

	newTarget := func(opts structs.DiscoveryTargetOpts) *structs.DiscoveryTarget {
		t := structs.NewDiscoveryTarget(opts)
		t.SNI = connect.TargetSNI(t, connect.TestTrustDomain)
		t.Name = t.SNI
		t.ConnectTimeout = 5 * time.Second // default
		return t
	}

	testutil.RunStep(t, "no exported services", func(t *testing.T) {
		expect := &structs.ExportedServiceList{}

		idx, got, err := s.ExportedServicesForPeer(ws, id, "dc1")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Equal(t, expect, got)
	})

	testutil.RunStep(t, "config entry with exact service names", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: "ap1"}))
		lastIdx++
		require.NoError(t, s.NamespaceWrite(lastIdx, &pbnamespace.Namespace{Partition: "ap1", Name: "finance"}, false))
		lastIdx++
		require.NoError(t, s.NamespaceWrite(lastIdx, &pbnamespace.Namespace{Partition: "ap1", Name: "db"}, true))
		lastIdx++
		require.NoError(t, s.NamespaceWrite(lastIdx, &pbnamespace.Namespace{Partition: "ap1", Name: "api"}, false))

		ensureConfigEntry(t, &structs.ServiceResolverConfigEntry{
			Kind:           structs.ServiceResolver,
			Name:           "mysql",
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "db"),
		})

		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					// Should be both a normal service and disco chain because it has a resolver.
					Name:      "mysql",
					Namespace: "db",
					Consumers: []structs.ServiceConsumer{
						{Peer: "my-peering"},
					},
				},
				{
					// Should be only a normal service.
					Name:      "redis",
					Namespace: "cache",
					Consumers: []structs.ServiceConsumer{
						{Peer: "my-peering"},
					},
				},
				{
					// Should not be included at all because different partition.
					Name:      "mongo",
					Namespace: "db",
					Consumers: []structs.ServiceConsumer{
						{Partition: "ap2"},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
		}
		ensureConfigEntry(t, entry)

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := &structs.ExportedServiceList{
			Services: []structs.ServiceName{
				{
					Name:           "redis",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "cache"),
				},
				{
					Name:           "mysql",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "db"),
				},
			},
			DiscoChains: map[structs.ServiceName]structs.ExportedDiscoveryChainInfo{
				newSN("ap1", "db", "mysql"): {
					Protocol: "tcp",
					TCPTargets: []*structs.DiscoveryTarget{
						newTarget(structs.DiscoveryTargetOpts{
							Service:    "mysql",
							Namespace:  "db",
							Partition:  "ap1",
							Datacenter: "dc1",
						}),
					},
				},
			},
		}

		idx, got, err := s.ExportedServicesForPeer(ws, id, "dc1")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Equal(t, expect, got)
	})

	financeMeta := acl.NewEnterpriseMetaWithPartition("ap1", "finance")
	apiMeta := acl.NewEnterpriseMetaWithPartition("ap1", "api")

	testutil.RunStep(t, "config entry with wildcard service name picks up service in namespace", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.EnsureNode(lastIdx, &structs.Node{
			Node: "foo", Address: "127.0.0.1", Partition: "ap1",
		}))

		// Service in different namespace to ignore
		lastIdx++
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{
			ID: "web", Service: "web", Port: 6000, EnterpriseMeta: apiMeta,
		}))

		// Gateway service to ignore
		lastIdx++
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{
			Kind: structs.ServiceKindMeshGateway, ID: "mgw", Service: "mgw", Port: 443, EnterpriseMeta: financeMeta}))

		lastIdx++
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{
			ID: "billing", Service: "billing", Port: 5000, EnterpriseMeta: financeMeta,
		}))
		lastIdx++
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{
			Kind:           structs.ServiceKindConnectProxy,
			ID:             "billing-sidecar-proxy",
			Service:        "billing-sidecar-proxy",
			Port:           5000,
			EnterpriseMeta: financeMeta,
			Proxy: structs.ConnectProxyConfig{
				DestinationServiceName: "billing",
			},
		}))

		// Ensure everything is L7-capable in all namespaces.
		ensureConfigEntry(t, &structs.ProxyConfigEntry{
			Kind: structs.ProxyDefaults,
			Name: structs.ProxyConfigGlobal,
			Config: map[string]interface{}{
				"protocol": "http",
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
		})

		// Add one disco chain to pick up and one to ignore.
		ensureConfigEntry(t, &structs.ServiceSplitterConfigEntry{
			Kind:           structs.ServiceSplitter,
			Name:           "splitter",
			EnterpriseMeta: financeMeta,
			Splits:         []structs.ServiceSplit{{Weight: 100}},
		})
		ensureConfigEntry(t, &structs.ServiceSplitterConfigEntry{
			Kind:           structs.ServiceSplitter,
			Name:           "initially-ignored-splitter",
			EnterpriseMeta: apiMeta,
			Splits:         []structs.ServiceSplit{{Weight: 100}},
		})
		ensureConfigEntry(t, &structs.ServiceResolverConfigEntry{
			Kind:           structs.ServiceResolver,
			Name:           "resolver",
			EnterpriseMeta: financeMeta,
		})

		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name:      structs.WildcardSpecifier,
					Namespace: "finance",
					Consumers: []structs.ServiceConsumer{
						{Peer: "my-peering"},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
		}
		ensureConfigEntry(t, entry)

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := &structs.ExportedServiceList{
			Services: []structs.ServiceName{
				{
					Name:           "billing",
					EnterpriseMeta: financeMeta,
				},
			},
			DiscoChains: map[structs.ServiceName]structs.ExportedDiscoveryChainInfo{
				newSN("ap1", "finance", "billing"): {
					Protocol: "http",
				},
				newSN("ap1", "finance", "resolver"): {
					Protocol: "http",
				},
				newSN("ap1", "finance", "splitter"): {
					Protocol: "http",
				},
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id, "dc1")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Equal(t, expect, got)
	})

	testutil.RunStep(t, "config entry with wildcard service names picks up new registrations", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{
			ID: "payments", Service: "payments", Port: 5000, EnterpriseMeta: financeMeta,
		}))

		// The proxy will be ignored, because it doesn't have a destination service.
		// lastIdx is NOT incremented, because this write should not have affected tableKindServiceNames
		// for the ServiceKindConnectEnabled index.
		require.NoError(t, s.EnsureService(lastIdx, "foo", &structs.NodeService{
			Kind:           structs.ServiceKindConnectProxy,
			ID:             "payments-proxy",
			Service:        "payments-proxy",
			Port:           5000,
			EnterpriseMeta: financeMeta,
		}))
		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := &structs.ExportedServiceList{
			Services: []structs.ServiceName{
				{
					Name:           "billing",
					EnterpriseMeta: financeMeta,
				},
				{
					Name:           "payments",
					EnterpriseMeta: financeMeta,
				},
				// NOTE: no payments-proxy here
			},
			DiscoChains: map[structs.ServiceName]structs.ExportedDiscoveryChainInfo{
				newSN("ap1", "finance", "billing"): {
					Protocol: "http",
				},
				newSN("ap1", "finance", "resolver"): {
					Protocol: "http",
				},
				newSN("ap1", "finance", "splitter"): {
					Protocol: "http",
				},
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id, "dc1")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Equal(t, expect, got)
	})

	testutil.RunStep(t, "config entry with wildcard service names picks up service deletions", func(t *testing.T) {
		lastIdx++
		require.NoError(t, s.DeleteService(lastIdx, "foo", "billing", &financeMeta, ""))

		lastIdx++
		require.NoError(t, s.DeleteConfigEntry(lastIdx, structs.ServiceSplitter, "splitter", &financeMeta))

		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		expect := &structs.ExportedServiceList{
			Services: []structs.ServiceName{
				{
					Name:           "payments",
					EnterpriseMeta: financeMeta,
				},
				// NOTE: no payments-proxy here
			},
			DiscoChains: map[structs.ServiceName]structs.ExportedDiscoveryChainInfo{
				newSN("ap1", "finance", "resolver"): {
					Protocol: "http",
				},
			},
		}
		idx, got, err := s.ExportedServicesForPeer(ws, id, "dc1")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Equal(t, expect, got)
	})

	testutil.RunStep(t, "deleting the config entry clears exported services", func(t *testing.T) {
		expect := &structs.ExportedServiceList{}

		require.NoError(t, s.DeleteConfigEntry(lastIdx, structs.ExportedServices, "ap1", structs.NodeEnterpriseMetaInPartition("ap1")))
		idx, got, err := s.ExportedServicesForPeer(ws, id, "dc1")
		require.NoError(t, err)
		require.Equal(t, lastIdx, idx)
		require.Equal(t, expect, got)
	})
}

func TestStateStore_PeeredServices_Enterprise(t *testing.T) {
	// The tests will:
	// - setup peering, services, nodes and config entries in the state store
	// - verify peered services result is populated correctly for different config entries
	// - delete the config entry for exported service
	// - verify peered services result is empty
	//
	// Layout:
	// - ap1 partition:
	//		api namespace:
	//			api service
	//			web service
	// - ap2 partition:
	//		db namespace:
	//			mysql service
	//			redis service
	//			mongo service
	s := NewStateStore(nil)

	var lastIdx uint64

	var (
		peerID1 = testUUID()
		peerID2 = testUUID()
		peerID3 = testUUID()
	)

	lastIdx++
	peer1ap1 := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        peerID1,
			Name:      "peer1",
			Partition: "ap1",
		},
	}
	require.NoError(t, s.PeeringWrite(lastIdx, peer1ap1))

	lastIdx++
	peer2ap1 := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        peerID2,
			Name:      "peer2",
			Partition: "ap2",
		},
	}
	require.NoError(t, s.PeeringWrite(lastIdx, peer2ap1))

	// peer3 is also in ap1 so that we can verify multiple peer exports later
	lastIdx++
	peer3ap1 := &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        peerID3,
			Name:      "peer3",
			Partition: "ap1",
		},
	}
	require.NoError(t, s.PeeringWrite(lastIdx, peer3ap1))

	{
		q := Query{Value: "peer1", EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition("ap1")}
		_, p, err := s.PeeringRead(nil, q)
		require.NoError(t, err)
		require.NotNil(t, p)
	}
	{
		q := Query{Value: "peer2", EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition("ap2")}
		_, p, err := s.PeeringRead(nil, q)
		require.NoError(t, err)
		require.NotNil(t, p)
	}

	// create partitions
	lastIdx++
	require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: "ap1"}))
	lastIdx++
	require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: "ap2"}))

	// create namespaces
	lastIdx++
	require.NoError(t, s.NamespaceWrite(lastIdx, &pbnamespace.Namespace{Name: "api", Partition: "ap1"}, true))
	lastIdx++
	require.NoError(t, s.NamespaceWrite(lastIdx, &pbnamespace.Namespace{Name: "db", Partition: "ap2"}, true))

	// create a node for the ap1 partition
	fooNode := &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "ap1"}
	lastIdx++
	require.NoError(t, s.EnsureNode(lastIdx, fooNode))

	// create a node for the ap2 partition
	barNode := &structs.Node{Node: "bar", Address: "127.0.0.1", Partition: "ap2"}
	lastIdx++
	require.NoError(t, s.EnsureNode(lastIdx, barNode))

	// setup 'api' namespace with services called 'api' and 'web'
	apiMeta := acl.NewEnterpriseMetaWithPartition("ap1", "api")
	apiSvc := structs.NodeService{ID: "api", Service: "api", Port: 6000, EnterpriseMeta: apiMeta}
	webSvc := structs.NodeService{ID: "web", Service: "web", Port: 6001, EnterpriseMeta: apiMeta}

	lastIdx++
	require.NoError(t, s.EnsureService(lastIdx, fooNode.Node, &apiSvc))
	lastIdx++
	require.NoError(t, s.EnsureService(lastIdx, fooNode.Node, &webSvc))

	// setup 'db' namespace with services called 'mysql', 'redis' and 'mongo'
	dbMeta := acl.NewEnterpriseMetaWithPartition("ap2", "db")
	mysqlSvc := structs.NodeService{ID: "mysql", Service: "mysql", Port: 6002, EnterpriseMeta: dbMeta}
	redisSvc := structs.NodeService{ID: "redis", Service: "redis", Port: 6003, EnterpriseMeta: dbMeta}
	mongoSvc := structs.NodeService{ID: "mongo", Service: "mongo", Port: 6004, EnterpriseMeta: dbMeta}

	lastIdx++
	require.NoError(t, s.EnsureService(lastIdx, barNode.Node, &mysqlSvc))
	lastIdx++
	require.NoError(t, s.EnsureService(lastIdx, barNode.Node, &redisSvc))
	lastIdx++
	require.NoError(t, s.EnsureService(lastIdx, barNode.Node, &mongoSvc))

	// add a service to the default namespace so that we can verify its export when using wildcards
	defaultMeta := *structs.NodeEnterpriseMetaInPartition("ap1")
	defaultSvc := structs.NodeService{ID: "default", Service: "default", Port: 6005, EnterpriseMeta: defaultMeta}
	lastIdx++
	require.NoError(t, s.EnsureService(lastIdx, fooNode.Node, &defaultSvc))

	ws := memdb.NewWatchSet()

	testutil.RunStep(t, "no peered services", func(t *testing.T) {
		idx, peers, err := s.PeeringsForService(ws, "web", apiMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(0), idx) // index of the config entries table
		require.Empty(t, peers)
	})

	testutil.RunStep(t, "export service with exact names", func(t *testing.T) {
		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name:      "web",
					Namespace: "api",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "peer1",
						},
					},
				},
			},
		}
		lastIdx++
		require.NoError(t, entry.Normalize())
		require.NoError(t, s.EnsureConfigEntry(lastIdx, entry))
		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		// web should be exported to peer1
		{
			expect := []*pbpeering.Peering{
				{
					Name:      "peer1",
					Partition: "ap1",
				},
			}
			idx, got, err := s.PeeringsForService(ws, "web", apiMeta)
			require.NoError(t, err)
			require.Equal(t, lastIdx, idx)
			require.Len(t, got, 1)
			require.Equal(t, expect[0].Name, got[0].Name)
			require.Equal(t, expect[0].Partition, got[0].Partition)
		}

		// api should not be exported
		{
			idx, got, err := s.PeeringsForService(ws, "api", apiMeta)
			require.NoError(t, err)
			require.Equal(t, lastIdx, idx)
			require.Empty(t, got)
		}
		// cleanup the config entry
		lastIdx++
		require.NoError(t, s.DeleteConfigEntry(lastIdx, structs.ExportedServices, "ap1", entry.GetEnterpriseMeta()))
	})

	testutil.RunStep(t, "config entry with wildcard service name and exact namespace", func(t *testing.T) {
		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap2",
			Services: []structs.ExportedService{
				{
					Name:      structs.WildcardSpecifier,
					Namespace: "db",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "peer2",
						},
					},
				},
			},
		}
		lastIdx++
		require.NoError(t, entry.Normalize())
		require.NoError(t, s.EnsureConfigEntry(lastIdx, entry))
		require.True(t, watchFired(ws))
		ws = memdb.NewWatchSet()

		// all services in the db namespace should be exported to peer2
		expect := []*pbpeering.Peering{
			{
				Name:      "peer2",
				Partition: "ap2",
			},
		}
		for _, svcName := range []string{"mysql", "redis", "mongo"} {
			idx, got, err := s.PeeringsForService(ws, svcName, dbMeta)
			require.NoError(t, err)
			require.Equal(t, lastIdx, idx)
			require.Len(t, got, 1)
			require.Equal(t, expect[0].Name, got[0].Name)
			require.Equal(t, expect[0].Partition, got[0].Partition)
		}
		// cleanup the config entry
		lastIdx++
		require.NoError(t, s.DeleteConfigEntry(lastIdx, structs.ExportedServices, "ap2", entry.GetEnterpriseMeta()))
	})
	testutil.RunStep(t, "config entry with wildcard service name and wildcard namespace", func(t *testing.T) {
		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name:      structs.WildcardSpecifier,
					Namespace: structs.WildcardSpecifier,
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "peer1",
						},
						{
							Peer: "peer3",
						},
					},
				},
			},
		}
		lastIdx++
		require.NoError(t, entry.Normalize())
		require.NoError(t, s.EnsureConfigEntry(lastIdx, entry))

		// all services in all namespaces in ap1 partition should be exported to peer1 and peer2
		expect := []*pbpeering.Peering{
			{
				Name:      "peer1",
				Partition: "ap1",
			},
			{
				Name:      "peer3",
				Partition: "ap1",
			},
		}
		for _, svc := range []struct {
			name string
			meta acl.EnterpriseMeta
		}{
			{"web", apiMeta},
			{"api", apiMeta},
			{"default", defaultMeta},
		} {
			idx, got, err := s.PeeringsForService(ws, svc.name, svc.meta)
			require.NoError(t, err)
			require.Equal(t, lastIdx, idx)
			require.Len(t, got, 2)
			require.Equal(t, expect[0].Name, got[0].Name)
			require.Equal(t, expect[0].Partition, got[0].Partition)
			require.Equal(t, expect[1].Name, got[1].Name)
			require.Equal(t, expect[1].Partition, got[1].Partition)
		}
		// cleanup the config entry
		lastIdx++
		require.NoError(t, s.DeleteConfigEntry(lastIdx, structs.ExportedServices, "ap1", entry.GetEnterpriseMeta()))
	})

	testutil.RunStep(t, "deleting the config entry clears results", func(t *testing.T) {
		entry := &structs.ExportedServicesConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name:      structs.WildcardSpecifier,
					Namespace: structs.WildcardSpecifier,
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "peer1",
						},
						{
							Peer: "peer3",
						},
					},
				},
			},
		}
		lastIdx++
		require.NoError(t, entry.Normalize())
		require.NoError(t, s.EnsureConfigEntry(lastIdx, entry))

		// verify exports
		expect := []*pbpeering.Peering{
			{
				Name:      "peer1",
				Partition: "ap1",
			},
			{
				Name:      "peer3",
				Partition: "ap1",
			},
		}
		{
			idx, got, err := s.PeeringsForService(ws, "api", apiMeta)
			require.NoError(t, err)
			require.Equal(t, lastIdx, idx)
			require.Len(t, got, 2)
			require.Equal(t, expect[0].Name, got[0].Name)
			require.Equal(t, expect[0].Partition, got[0].Partition)
			require.Equal(t, expect[1].Name, got[1].Name)
			require.Equal(t, expect[1].Partition, got[1].Partition)
		}

		// delete the config entry
		lastIdx++
		require.NoError(t, s.DeleteConfigEntry(lastIdx, structs.ExportedServices, "ap1", entry.GetEnterpriseMeta()))

		// verify that the exports are gone
		{
			idx, got, err := s.PeeringsForService(ws, "api", apiMeta)
			require.NoError(t, err)
			require.Equal(t, lastIdx, idx)
			require.Empty(t, got)
		}
	})
}

func insertDummyPeeringsInPartitions(t *testing.T, s *Store, idx uint64) uint64 {
	err := s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name: "initial",
			ID:   "f56b378a-34d4-488c-8413-2862b5389353",
		},
	})
	require.NoError(t, err)
	idx++

	err = s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name: "foo",
			ID:   testFooPeerID,
		},
	})
	require.NoError(t, err)
	idx++
	err = s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:      "foo",
			ID:        testPart1FooPeerID,
			Partition: "part1",
		},
	})
	require.NoError(t, err)
	idx++

	err = s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name: "bar",
			ID:   "01e17bff-241e-4bc8-b768-0b346f0daef7",
		},
	})
	require.NoError(t, err)
	idx++
	err = s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:      "bar",
			ID:        "314d005d-bb27-4776-92be-391b18884176",
			Partition: "part1",
		},
	})
	require.NoError(t, err)
	idx++

	err = s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name: "baz",
			ID:   "5f395387-bf4e-4104-82d3-391e5b3603bf",
		},
	})
	require.NoError(t, err)
	idx++
	err = s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:      "baz",
			ID:        "224dc750-2db9-4296-8adf-56f5e5642500",
			Partition: "part1",
		},
	})
	require.NoError(t, err)
	idx++

	return idx
}
