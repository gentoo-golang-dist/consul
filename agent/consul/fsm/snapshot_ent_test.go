//go:build consulent
// +build consulent

package fsm

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/raft"

	"github.com/hashicorp/consul-net-rpc/go-msgpack/codec"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestFSM_RestoreDataFromDeletedNamespace(t *testing.T) {
	logger := testutil.Logger(t)

	fsm := NewFromDeps(Deps{
		Logger: logger,
		NewStateStore: func() *state.Store {
			return state.NewStateStore(nil)
		},
		StorageBackend: newStorageBackend(t, &testRaftHandle{}),
	})

	// insert 2 namespaces
	require.NoError(t, fsm.state.NamespaceWrite(25, &pbnamespace.Namespace{
		Name: "foo",
	}, true))
	require.NoError(t, fsm.state.NamespaceWrite(25, &pbnamespace.Namespace{
		Name: "bar",
	}, true))

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	barMeta := acl.EnterpriseMeta{Namespace: "bar"}

	// insert acl tokens
	require.NoError(t, fsm.state.ACLTokenSet(26, &structs.ACLToken{
		AccessorID:     "feda355f-54bb-4287-8b33-dd0b70101905",
		SecretID:       "87fa5749-2479-4332-8c51-283cc0ca6ac1",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.ACLTokenSet(26, &structs.ACLToken{
		AccessorID:     "4f5884ae-a8bf-4204-901b-5ec3d4829494",
		SecretID:       "81e8132c-5402-4df1-b8a7-5a1a1ba1cbb2",
		EnterpriseMeta: barMeta,
	}))

	// insert acl roles
	require.NoError(t, fsm.state.ACLRoleSet(26, &structs.ACLRole{
		ID:             "feda355f-54bb-4287-8b33-dd0b70101905",
		Name:           "87fa5749-2479-4332-8c51-283cc0ca6ac1",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.ACLRoleSet(26, &structs.ACLRole{
		ID:             "4f5884ae-a8bf-4204-901b-5ec3d4829494",
		Name:           "81e8132c-5402-4df1-b8a7-5a1a1ba1cbb2",
		EnterpriseMeta: barMeta,
	}))

	// insert acl policies
	require.NoError(t, fsm.state.ACLPolicySet(26, &structs.ACLPolicy{
		ID:             "feda355f-54bb-4287-8b33-dd0b70101905",
		Name:           "87fa5749-2479-4332-8c51-283cc0ca6ac1",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.ACLPolicySet(26, &structs.ACLPolicy{
		ID:             "4f5884ae-a8bf-4204-901b-5ec3d4829494",
		Name:           "81e8132c-5402-4df1-b8a7-5a1a1ba1cbb2",
		EnterpriseMeta: barMeta,
	}))

	// insert acl auth methods
	require.NoError(t, fsm.state.ACLAuthMethodSet(26, &structs.ACLAuthMethod{
		Name:           "feda355f-54bb-4287-8b33-dd0b70101905",
		Type:           "87fa5749-2479-4332-8c51-283cc0ca6ac1",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.ACLAuthMethodSet(26, &structs.ACLAuthMethod{
		Name:           "4f5884ae-a8bf-4204-901b-5ec3d4829494",
		Type:           "81e8132c-5402-4df1-b8a7-5a1a1ba1cbb2",
		EnterpriseMeta: barMeta,
	}))

	// insert acl binding rules
	require.NoError(t, fsm.state.ACLBindingRuleSet(26, &structs.ACLBindingRule{
		AuthMethod:     "feda355f-54bb-4287-8b33-dd0b70101905",
		ID:             "87fa5749-2479-4332-8c51-283cc0ca6ac1",
		BindType:       structs.BindingRuleBindTypeService,
		BindName:       "test-service",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.ACLBindingRuleSet(26, &structs.ACLBindingRule{
		AuthMethod:     "4f5884ae-a8bf-4204-901b-5ec3d4829494",
		ID:             "81e8132c-5402-4df1-b8a7-5a1a1ba1cbb2",
		BindType:       structs.BindingRuleBindTypeService,
		BindName:       "test-service",
		EnterpriseMeta: barMeta,
	}))

	// insert kv entries
	require.NoError(t, fsm.state.KVSSet(26, &structs.DirEntry{
		Key:            "test",
		Value:          []byte("value"),
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.KVSSet(26, &structs.DirEntry{
		Key:            "test",
		Value:          []byte("value"),
		EnterpriseMeta: barMeta,
	}))

	// insert a node
	require.NoError(t, fsm.state.EnsureNode(26, &structs.Node{
		ID:         "a9332874-14c2-41b8-824a-0d80c3a8416c",
		Node:       "test-node",
		Address:    "198.18.0.1",
		Datacenter: "dc1",
	}))

	// insert some sessions
	require.NoError(t, fsm.state.SessionCreate(26, &structs.Session{
		ID:             "88b78723-61cd-43bf-bb6b-6ae3a49bc3ee",
		Behavior:       structs.SessionKeysRelease,
		Node:           "test-node",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.SessionCreate(26, &structs.Session{
		ID:             "bd48c545-9326-49b3-8da3-574b9f046ce8",
		Behavior:       structs.SessionKeysRelease,
		Node:           "test-node",
		EnterpriseMeta: barMeta,
	}))

	// insert some config entries
	require.NoError(t, fsm.state.EnsureConfigEntry(26, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test-service",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.EnsureConfigEntry(26, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test-service",
		EnterpriseMeta: barMeta,
	}))

	// insert some services
	require.NoError(t, fsm.state.EnsureService(26, "test-node", &structs.NodeService{
		ID:             "test-service",
		Service:        "test-service",
		Port:           1234,
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.EnsureService(26, "test-node", &structs.NodeService{
		ID:             "test-service",
		Service:        "test-service",
		Port:           1234,
		EnterpriseMeta: barMeta,
	}))

	// insert some checks
	require.NoError(t, fsm.state.EnsureCheck(26, &structs.HealthCheck{
		Node:           "test-node",
		CheckID:        "test-check",
		Name:           "test-check",
		ServiceID:      "test-service",
		ServiceName:    "test-service",
		EnterpriseMeta: fooMeta,
	}))

	require.NoError(t, fsm.state.EnsureCheck(26, &structs.HealthCheck{
		Node:           "test-node",
		CheckID:        "test-check",
		Name:           "test-check",
		ServiceID:      "test-service",
		ServiceName:    "test-service",
		EnterpriseMeta: barMeta,
	}))

	// now mark both for deletion
	now := time.Now()
	require.NoError(t, fsm.state.NamespaceWrite(27, &pbnamespace.Namespace{
		Name:      "foo",
		DeletedAt: timestamppb.New(now),
	}, true))
	require.NoError(t, fsm.state.NamespaceWrite(27, &pbnamespace.Namespace{
		Name:      "bar",
		DeletedAt: timestamppb.New(now),
	}, true))

	// actually delete the "bar" namespace"
	require.NoError(t, fsm.state.NamespaceDelete(28, state.Query{Value: "bar"}))

	// Create the new snapshot
	snap, err := fsm.Snapshot()
	require.NoError(t, err)
	defer snap.Release()

	// Persist the data to the snapshot
	buf := bytes.NewBuffer(nil)
	sink := &MockSink{buf, false}
	require.NoError(t, snap.Persist(sink))

	// Try to restore on a new FSM
	fsm2 := NewFromDeps(Deps{
		Logger: logger,
		NewStateStore: func() *state.Store {
			return state.NewStateStore(nil)
		},
		StorageBackend: newStorageBackend(t, &testRaftHandle{}),
	})

	// Do a restore - we should not get errors about restoring the data
	require.NoError(t, fsm2.Restore(sink))

	// check that the tokens got restored
	_, token, err := fsm.state.ACLTokenGetByAccessor(nil, "feda355f-54bb-4287-8b33-dd0b70101905", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, token)

	_, token, err = fsm.state.ACLTokenGetByAccessor(nil, "4f5884ae-a8bf-4204-901b-5ec3d4829494", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, token)

	// check that the roles got restored
	_, role, err := fsm.state.ACLRoleGetByID(nil, "feda355f-54bb-4287-8b33-dd0b70101905", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, role)

	_, role, err = fsm.state.ACLRoleGetByID(nil, "4f5884ae-a8bf-4204-901b-5ec3d4829494", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, role)

	// check that the policies got restored
	_, policy, err := fsm.state.ACLPolicyGetByID(nil, "feda355f-54bb-4287-8b33-dd0b70101905", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, policy)

	_, policy, err = fsm.state.ACLPolicyGetByID(nil, "4f5884ae-a8bf-4204-901b-5ec3d4829494", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, policy)

	// check that the auth methods got restored
	_, method, err := fsm.state.ACLAuthMethodGetByName(nil, "feda355f-54bb-4287-8b33-dd0b70101905", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, method)

	_, method, err = fsm.state.ACLAuthMethodGetByName(nil, "4f5884ae-a8bf-4204-901b-5ec3d4829494", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, method)

	// check that the binding rules got restored
	_, rule, err := fsm.state.ACLBindingRuleGetByID(nil, "87fa5749-2479-4332-8c51-283cc0ca6ac1", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, rule)

	_, rule, err = fsm.state.ACLBindingRuleGetByID(nil, "81e8132c-5402-4df1-b8a7-5a1a1ba1cbb2", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, rule)

	// check that the kv entries were restored
	_, kv, err := fsm.state.KVSGet(nil, "test", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, kv)

	_, kv, err = fsm.state.KVSGet(nil, "test", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, kv)

	// check that the sessions were restored
	_, sess, err := fsm.state.SessionGet(nil, "88b78723-61cd-43bf-bb6b-6ae3a49bc3ee", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, sess)

	_, sess, err = fsm.state.SessionGet(nil, "bd48c545-9326-49b3-8da3-574b9f046ce8", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, sess)

	// check that the config entries were restored
	_, entry, err := fsm.state.ConfigEntry(nil, structs.ServiceDefaults, "test-service", &fooMeta)
	require.NoError(t, err)
	require.NotNil(t, entry)

	_, entry, err = fsm.state.ConfigEntry(nil, structs.ServiceDefaults, "test-service", &barMeta)
	require.NoError(t, err)
	require.NotNil(t, entry)

	// check that the services were restored
	_, svc, err := fsm.state.NodeService(nil, "test-node", "test-service", &fooMeta, "")
	require.NoError(t, err)
	require.NotNil(t, svc)

	_, svc, err = fsm.state.NodeService(nil, "test-node", "test-service", &barMeta, "")
	require.NoError(t, err)
	require.NotNil(t, svc)

	// ensure that the checks were restored
	_, chks, err := fsm.state.ServiceChecks(nil, "test-service", &fooMeta, "")
	require.NoError(t, err)
	require.Len(t, chks, 1)

	_, chks, err = fsm.state.ServiceChecks(nil, "test-service", &barMeta, "")
	require.NoError(t, err)
	require.Len(t, chks, 1)
}

func TestFSM_SnapshotRestore_Ent_WithAreas(t *testing.T) {
	testFSM_SnapshotRestore_Ent(t, false)
}

func TestFSM_SnapshotRestore_Ent_WithPartitions(t *testing.T) {
	testFSM_SnapshotRestore_Ent(t, true)
}

func testFSM_SnapshotRestore_Ent(t *testing.T, partitionsInsteadOfAreas bool) {
	// TODO(partitions): actually test restoring partitioned and namespaced data

	logger := testutil.Logger(t)

	fsm := NewFromDeps(Deps{
		Logger: logger,
		NewStateStore: func() *state.Store {
			return state.NewStateStore(nil)
		},
		StorageBackend: newStorageBackend(t, &testRaftHandle{}),
	})

	// Add some state
	var area structs.Area
	if !partitionsInsteadOfAreas {
		area = structs.Area{
			ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
			PeerDatacenter: "dc2",
		}
		require.NoError(t, fsm.state.AreaSet(15, &area))
	}

	require.NoError(t, fsm.state.NamespaceWrite(25, &pbnamespace.Namespace{
		Name: "foo",
	}, true))

	if partitionsInsteadOfAreas {
		require.NoError(t, fsm.state.PartitionWrite(30, &pbpartition.Partition{
			Name: "bar",
		}))
	}

	require.NoError(t, fsm.state.PeeringWrite(35, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			ID:        "1fabcd52-1d46-49b0-b1d8-71559aee47f5",
			Name:      "qux",
			Partition: "qux",
		},
	}))

	require.NoError(t, fsm.state.PeeringTrustBundleWrite(36, &pbpeering.PeeringTrustBundle{
		TrustDomain: "qux.com",
		PeerName:    "qux",
		Partition:   "qux",
		RootPEMs:    []string{"qux certificate bundle"},
	}))

	// Snapshot
	snap, err := fsm.Snapshot()
	require.NoError(t, err)
	defer snap.Release()

	// although license managed in the state store is going away we need to be able to restore
	// snapshots that would have the license within it. This registers the persister to inject
	// a license in the exact same manner as it would have done previously. In this way
	// we can ensure that we will not panic on seeing "unknown" data whether the leader is
	// on a newer version and is restoring an older snapshot or this is during an upgrade and
	// the new nodes are receiving a snapshot from the leader to get caught up.
	registerPersister(func(s *snapshot, sink raft.SnapshotSink, encoder *codec.Encoder) error {
		lic := structs.StoredLicense{
			Valid:  true,
			Signed: "this is not the license you are looking for",
		}

		if _, err := sink.Write([]byte{byte(structs.LicenseRequestType)}); err != nil {
			return err
		}
		if err := encoder.Encode(lic); err != nil {
			return err
		}
		return nil
	})

	// Persist
	buf := bytes.NewBuffer(nil)
	sink := &MockSink{buf, false}
	require.NoError(t, snap.Persist(sink))

	// now "deregister" the latest persister so that we don't negatively impact other
	// tests
	persisters = persisters[0 : len(persisters)-1]

	// Try to restore on a new FSM
	fsm2 := NewFromDeps(Deps{
		Logger: logger,
		NewStateStore: func() *state.Store {
			return state.NewStateStore(nil)
		},
		StorageBackend: newStorageBackend(t, &testRaftHandle{}),
	})

	// Do a restore
	require.NoError(t, fsm2.Restore(sink))

	if !partitionsInsteadOfAreas {
		// Verify areas are restored.
		_, areas, err := fsm2.state.AreaList(nil)
		require.NoError(t, err)
		require.Len(t, areas, 1)
		require.Equal(t, areas[0], &area)
	}

	// Verify namespace is restored
	_, nsRestored, err := fsm2.state.NamespaceRead(nil, state.Query{Value: "foo"})
	require.NoError(t, err)
	require.NotNil(t, nsRestored)
	require.Equal(t, "foo", nsRestored.Name)

	idx, _, _ := fsm2.state.NamespaceRead(nil, state.Query{Value: "doesnt-exist"})
	require.Equal(t, uint64(25), idx)

	if partitionsInsteadOfAreas {
		// Verify partition is restored
		_, partitionRestored, err := fsm2.state.PartitionRead(nil, "bar")
		require.NoError(t, err)
		require.NotNil(t, partitionRestored)
		require.Equal(t, "bar", partitionRestored.Name)
	}

	// Verify peering is restored
	idx, prngRestored, err := fsm2.state.PeeringRead(nil, state.Query{
		Value:          "qux",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "qux"},
	})
	require.NoError(t, err)
	require.Equal(t, uint64(36), idx)
	require.NotNil(t, prngRestored)
	require.Equal(t, "qux", prngRestored.Name)

	// Verify peering trust bundle is restored
	idx, ptbRestored, err := fsm2.state.PeeringTrustBundleRead(nil, state.Query{
		Value:          "qux",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "qux"},
	})
	require.NoError(t, err)
	require.Equal(t, uint64(36), idx)
	require.NotNil(t, ptbRestored)
	require.Equal(t, "qux.com", ptbRestored.TrustDomain)
	require.Equal(t, "qux", ptbRestored.PeerName)
	require.Len(t, ptbRestored.RootPEMs, 1)
	require.Equal(t, "qux certificate bundle", ptbRestored.RootPEMs[0])

	// Snapshot
	snap, err = fsm2.Snapshot()
	require.NoError(t, err)
	defer snap.Release()

	// Persist
	buf = bytes.NewBuffer(nil)
	sink = &MockSink{buf, false}
	require.NoError(t, snap.Persist(sink))

	// Try to restore on the old FSM and make sure it abandons the old state
	// store.
	abandonCh := fsm.state.AbandonCh()
	require.NoError(t, fsm.Restore(sink))
	select {
	case <-abandonCh:
	default:
		require.Fail(t, "Did not abandon")
	}
}

// This test asserts that ServiceVirtualIP, which made a breaking change
// in 1.13.0, can still restore from older snapshots which use the old
// state.ServiceVirtualIP type.
func Test_restoreServiceVirtualIP_EnterpriseMeta(t *testing.T) {
	psn := structs.PeeredServiceName{
		ServiceName: structs.ServiceName{
			Name: "foo",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "alpha",
				Namespace: "ns1",
			},
		},
	}

	run := func(t *testing.T, input interface{}) {
		t.Helper()

		var b []byte
		buf := bytes.NewBuffer(b)
		// Encode input
		encoder := codec.NewEncoder(buf, structs.MsgpackHandle)
		require.NoError(t, encoder.Encode(input))

		// Create a decoder
		dec := codec.NewDecoder(buf, structs.MsgpackHandle)

		logger := testutil.Logger(t)

		fsm := NewFromDeps(Deps{
			Logger: logger,
			NewStateStore: func() *state.Store {
				return state.NewStateStore(nil)
			},
			StorageBackend: newStorageBackend(t, &testRaftHandle{}),
		})

		restore := fsm.State().Restore()

		// Call restore
		require.NoError(t, restoreServiceVirtualIP(nil, restore, dec))
		require.NoError(t, restore.Commit())

		ip, err := fsm.State().VirtualIPForService(psn)
		require.NoError(t, err)

		// 240->224 due to addIPOffset
		require.Equal(t, "224.0.0.2", ip)
	}

	t.Run("new ServiceVirtualIP with PeeredServiceName", func(t *testing.T) {
		run(t, state.ServiceVirtualIP{
			Service:   psn,
			IP:        net.ParseIP("240.0.0.2"),
			RaftIndex: structs.RaftIndex{},
		})
	})
	t.Run("pre-1.13.0 ServiceVirtualIP with ServiceName", func(t *testing.T) {
		type compatServiceVirtualIP struct {
			Service   structs.ServiceName
			IP        net.IP
			RaftIndex structs.RaftIndex
		}

		run(t, compatServiceVirtualIP{
			Service: structs.ServiceName{
				Name: "foo",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "alpha",
					Namespace: "ns1",
				},
			},
			IP:        net.ParseIP("240.0.0.2"),
			RaftIndex: structs.RaftIndex{},
		})
	})
}
