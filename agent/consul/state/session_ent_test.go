//go:build consulent
// +build consulent

package state

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/types"
)

// If no namespace is provided, the default namespace should be injected
func TestStateStore_SessionCreate_DefaultNamespace(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Session with invalid namespace should not be created
	testRegisterNode(t, s, 1, "node1")
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "dne"},
	}
	err := s.SessionCreate(2, sess)
	if err == nil || !strings.Contains(err.Error(), "failed inserting session") {
		t.Fatalf("invalid namespace error, got: %#v", err)
	}

	// Valid session is able to register
	testRegisterNode(t, s, 1, "node1")
	sess = &structs.Session{
		ID:   testUUID(),
		Node: "node1",
	}
	err = s.SessionCreate(2, sess)
	if err != nil {
		t.Fatalf("err creating session: %s", err)
	}

	// Retrieve the session again
	_, session, err := s.SessionGet(nil, sess.ID, structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err getting session: %s", err)
	}

	// Ensure the session looks correct and default namespace was inferred
	expect := &structs.Session{
		ID:       sess.ID,
		Behavior: structs.SessionKeysRelease,
		Node:     "node1",
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 2,
		},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	}
	assert.Equal(t, session, expect)
}

func TestStateStore_SessionCreateGet_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Valid session is able to register
	testRegisterNode(t, s, 1, "node1")
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	err = s.SessionCreate(2, sess)
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	// Retrieve the session again
	idx, session, err := s.SessionGet(nil, sess.ID, &structs.EnterpriseMeta{Namespace: "product"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Ensure the session looks correct and default namespace was inferred
	expect := &structs.Session{
		ID:       sess.ID,
		Behavior: structs.SessionKeysRelease,
		Node:     "node1",
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 2,
		},
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product", Partition: pbpartition.DefaultName},
	}
	assert.Equal(t, session, expect)
}

func TestStateStore_SessionCreateGet_Full_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	prodMeta := structs.EnterpriseMeta{Namespace: "product", Partition: pbpartition.DefaultName}

	// SessionGet returns nil if the session doesn't exist
	ws := memdb.NewWatchSet()
	idx, session, err := s.SessionGet(ws, testUUID(), structs.DefaultEnterpriseMetaInDefaultPartition())
	if session != nil || err != nil {
		t.Fatalf("expected (nil, nil), got: (%#v, %#v)", session, err)
	}
	if idx != 0 {
		t.Fatalf("bad index: %d", idx)
	}

	// Valid session is able to register
	testRegisterNode(t, s, 1, "node1")
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: prodMeta,
	}
	if err := s.SessionCreate(2, sess); err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx := s.maxIndex(partitionedAndNamespacedIndexEntryName(tableSessions, &sess.EnterpriseMeta)); idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Retrieve the session again
	ws = memdb.NewWatchSet()
	idx, session, err = s.SessionGet(ws, sess.ID, &prodMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Ensure the session looks correct and was assigned the
	// proper default value for session behavior.
	expect := &structs.Session{
		ID:             sess.ID,
		Behavior:       structs.SessionKeysRelease,
		Node:           "node1",
		EnterpriseMeta: prodMeta,
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 2,
		},
	}
	assert.Equal(t, expect, session)

	// Registering with a non-existent check is disallowed
	sess = &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		Checks:         []types.CheckID{"check1"},
		EnterpriseMeta: prodMeta,
	}
	err = s.SessionCreate(3, sess)
	if err == nil || !strings.Contains(err.Error(), "Missing check") {
		t.Fatalf("expected missing check error, got: %#v", err)
	}

	// Registering with a healthy check succeeds (doesn't hit the watch since
	// we are looking at the old session).
	testRegisterCheckWithPartition(t, s, 4, "node1", "", "check1", api.HealthPassing, prodMeta.Partition)
	if err := s.SessionCreate(5, sess); err != nil {
		t.Fatalf("err: %s", err)
	}
	if watchFired(ws) {
		t.Fatalf("bad")
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	// Check mappings were inserted
	{
		check, err := tx.First(tableSessionChecks, indexSession, Query{sess.ID, prodMeta})
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if check == nil {
			t.Fatalf("missing session check")
		}
		expectCheck := &sessionCheck{
			Node: "node1",
			CheckID: structs.CheckID{
				ID:             "check1",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			Session:        sess.ID,
			EnterpriseMeta: prodMeta,
		}
		if actual := check.(*sessionCheck); !reflect.DeepEqual(actual, expectCheck) {
			t.Fatalf("expected %#v, got: %#v", expectCheck, actual)
		}
	}

	// Register a session against two checks.
	testRegisterCheck(t, s, 5, "node1", "", "check2", api.HealthPassing)
	sess2 := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		Checks:         []types.CheckID{"check1", "check2"},
		EnterpriseMeta: prodMeta,
	}
	if err := s.SessionCreate(6, sess2); err != nil {
		t.Fatalf("err: %s", err)
	}

	checks, err := tx.Get(tableSessionChecks, indexSession, Query{sess2.ID, prodMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	for i, check := 0, checks.Next(); check != nil; i, check = i+1, checks.Next() {
		expectCheck := &sessionCheck{
			Node: "node1",
			CheckID: structs.CheckID{
				ID:             types.CheckID(fmt.Sprintf("check%d", i+1)),
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			Session:        sess2.ID,
			EnterpriseMeta: prodMeta,
		}
		if actual := check.(*sessionCheck); !reflect.DeepEqual(actual, expectCheck) {
			t.Fatalf("expected %#v, got: %#v", expectCheck, actual)
		}
	}
}

func TestStateStore_SessionList_SingleNamespace(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Listing when no sessions exist returns nil
	ws := memdb.NewWatchSet()
	idx, res, err := s.SessionList(ws, &structs.EnterpriseMeta{Namespace: "product"})
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Register some nodes
	testRegisterNode(t, s, 1, "node1")
	testRegisterNode(t, s, 2, "node2")
	testRegisterNode(t, s, 3, "node3")

	entMeta := structs.EnterpriseMeta{Namespace: "product"}

	// Create some sessions in the state store
	sessions := structs.Sessions{
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: entMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysRelease,
			EnterpriseMeta: entMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node3",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: entMeta,
		},
	}
	for i, session := range sessions {
		if err := s.SessionCreate(uint64(4+i), session); err != nil {
			t.Fatalf("err: %s", err)
		}
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// List out all of the sessions within one namespace
	idx, sessionList, err := s.SessionList(nil, &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}
	sessionMap := make(map[string]*structs.Session)
	for _, session := range sessionList {
		sessionMap[session.ID] = session
	}

	for _, expect := range sessions {
		assert.Equal(t, expect, sessionMap[expect.ID])
	}

	// There should not be any sessions in the default namespace
	_, sessionList, err = s.SessionList(nil, structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(sessionList) != 0 {
		t.Fatalf("there should not be any sessions in the default namespace")
	}
}

func TestStateStore_SessionList_AllNamespaces(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "teamA",
	}, false)
	require.NoError(t, err)

	// Create custom namespaces before associating new sessions
	err = s.NamespaceWrite(43, &pbnamespace.Namespace{
		Name: "teamB",
	}, false)
	require.NoError(t, err)

	// Register some nodes
	testRegisterNode(t, s, 1, "node1")
	testRegisterNode(t, s, 2, "node2")

	// Create some sessions in the state store
	sessions := structs.Sessions{
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamA"},
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysRelease,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamB"},
		},
		&structs.Session{
			ID:       testUUID(),
			Node:     "node2",
			Behavior: structs.SessionKeysRelease,
		},
	}
	for i, session := range sessions {
		if err := s.SessionCreate(uint64(4+i), session); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	// List out all of the sessions within all namespaces
	idx, sessionList, err := s.SessionList(nil, &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d, expected 6", idx)
	}
	sessionMap := make(map[string]*structs.Session)
	for _, session := range sessionList {
		sessionMap[session.ID] = session
	}

	for _, expect := range sessions {
		assert.Equal(t, expect, sessionMap[expect.ID])
	}
}

func TestStateStore_NodeSessions_SingleNamespace(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	entMeta := structs.EnterpriseMeta{Namespace: "ops"}
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: entMeta.Namespace,
	}, false)
	require.NoError(t, err)

	// Listing sessions with no results returns nil
	ws := memdb.NewWatchSet()

	idx, res, err := s.NodeSessions(ws, "node1", &structs.EnterpriseMeta{Namespace: "empty"})
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Create the nodes
	testRegisterNode(t, s, 1, "node1")

	// Register some sessions with the nodes
	sessions1 := structs.Sessions{
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMeta,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMeta,
		},
	}
	sessions2 := structs.Sessions{
		{
			ID:   testUUID(),
			Node: "node1",
		},
		{
			ID:   testUUID(),
			Node: "node1",
		},
		{
			ID:   testUUID(),
			Node: "node1",
		},
	}
	for i, sess := range append(sessions1, sessions2...) {
		if err := s.SessionCreate(uint64(3+i), sess); err != nil {
			t.Fatalf("err: %s", err)
		}
	}
	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	// Query all of the sessions within team A's namespace
	_, res, err = s.NodeSessions(nil, "node1", &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(res) != len(sessions1) {
		t.Fatalf("expected %d sessions, got %d", len(sessions1), len(res))
	}

	// NodeSessions without a namespace should be listed under the default
	_, res, err = s.NodeSessions(nil, "node1", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(res) != len(sessions2) {
		t.Fatalf("expected %d sessions, got %d", len(sessions1), len(res))
	}
}

func TestStateStore_NodeSessions_AllNamespaces(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "teamA",
	}, false)
	require.NoError(t, err)

	// Create custom namespaces before associating new sessions
	err = s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "teamB",
	}, false)
	require.NoError(t, err)

	// Listing sessions with no results returns nil
	ws := memdb.NewWatchSet()

	idx, res, err := s.NodeSessions(ws, "node1", &structs.EnterpriseMeta{Namespace: "empty"})
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Create the nodes
	testRegisterNode(t, s, 1, "node1")

	entMetaTeamA := structs.EnterpriseMeta{Namespace: "teamA"}
	entMetaTeamB := structs.EnterpriseMeta{Namespace: "teamB"}

	// Register some sessions with the nodes
	sessions1 := structs.Sessions{
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamA,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamA,
		},
	}
	sessions2 := structs.Sessions{
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamB,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamB,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamB,
		},
	}
	for i, sess := range append(sessions1, sessions2...) {
		if err := s.SessionCreate(uint64(3+i), sess); err != nil {
			t.Fatalf("err: %s", err)
		}
	}
	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	// Query all of the sessions within all namespaces
	_, res, err = s.NodeSessions(nil, "node1", &structs.EnterpriseMeta{Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(res) != len(sessions1)+len(sessions2) {
		t.Fatalf("expected %d sessions, got %d", len(sessions1)+len(sessions2), len(res))
	}
}

func TestStateStore_SessionDestroy_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Register a node.
	testRegisterNode(t, s, 1, "node1")

	// Register a new session
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(2, sess); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Destroy the session.
	if err := s.SessionDestroy(3, sess.ID, &entMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Check that the index was updated
	if idx := s.maxIndex(partitionedAndNamespacedIndexEntryName(tableSessions, &sess.EnterpriseMeta)); idx != 3 {
		t.Fatalf("bad index: %d", idx)
	}

	// Make sure the session is really gone.
	tx := s.db.Txn(false)
	sessions, err := tx.Get(tableSessions, indexID)
	if err != nil || sessions.Next() != nil {
		t.Fatalf("session should not exist")
	}
	tx.Abort()
}

func TestStateStore_Session_Snapshot_Restore_Namespaced(t *testing.T) {
	var idx uint64 = 1

	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(idx, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Register some nodes and checks.
	idx++
	testRegisterNode(t, s, idx, "node1")

	idx++
	testRegisterNode(t, s, idx, "node2")

	idx++
	testRegisterNode(t, s, idx, "node3")

	idx++
	testRegisterCheck(t, s, idx, "node1", "", "check1", api.HealthPassing)

	// Create some sessions in the state store.
	session1 := testUUID()
	entMeta := structs.EnterpriseMeta{Namespace: "product", Partition: pbpartition.DefaultName}
	sessions := structs.Sessions{
		&structs.Session{
			ID:             session1,
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			Checks:         []types.CheckID{"check1"},
			EnterpriseMeta: entMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysRelease,
			LockDelay:      10 * time.Second,
			EnterpriseMeta: entMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node3",
			Behavior:       structs.SessionKeysDelete,
			TTL:            "1.5s",
			EnterpriseMeta: entMeta,
		},
	}
	for _, session := range sessions {
		idx++
		if err := s.SessionCreate(idx, session); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	// Snapshot the sessions.
	snap := s.Snapshot()
	defer snap.Close()

	// Alter the real state store.
	idx++
	if err := s.SessionDestroy(idx, session1, &entMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Verify the snapshot.
	if index := snap.LastIndex(); index != idx-1 {
		t.Fatalf("bad index: %d, expected %d", index, idx)
	}
	iter, err := snap.Sessions()
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	var dump structs.Sessions
	for session := iter.Next(); session != nil; session = iter.Next() {
		sess := session.(*structs.Session)
		dump = append(dump, sess)

		found := false
		for i := range sessions {
			if sess.ID == sessions[i].ID {
				if !reflect.DeepEqual(sess, sessions[i]) {
					t.Fatalf("bad: %#v", sess)
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("bad: %#v", sess)
		}
	}

	// Restore the sessions into a new state store.
	func() {
		s := testStateStore(t)
		if err := s.writeTestEntMeta(); err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		err := s.NamespaceWrite(1, &pbnamespace.Namespace{
			Name: "product",
		}, false)
		require.NoError(t, err)

		restore := s.Restore()
		for _, session := range dump {
			if err := restore.Session(session); err != nil {
				t.Fatalf("err: %s", err)
			}
		}
		restore.Commit()

		// Read the restored sessions back out and verify that they
		// match.
		index, res, err := s.SessionList(nil, &entMeta)
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if index != idx-1 {
			t.Fatalf("bad index: %d, expected: %d", index, idx-1)
		}
		for _, sess := range res {
			found := false
			for i := range sessions {
				if sess.ID == sessions[i].ID {
					if !reflect.DeepEqual(sess, sessions[i]) {
						t.Fatalf("bad: %#v", sess)
					}
					found = true
				}
			}
			if !found {
				t.Fatalf("bad: %#v", sess)
			}
		}

		// Check that the index was updated.
		if index := s.maxIndex("sessions"); index != idx-1 {
			t.Fatalf("bad index: %d", index)
		}

		// Manually verify that the session check mapping got restored.
		tx := s.db.Txn(false)
		defer tx.Abort()

		check, err := tx.First(tableSessionChecks, indexSession, Query{session1, entMeta})
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if check == nil {
			t.Fatalf("missing session check")
		}
		expectCheck := &sessionCheck{
			Node: "node1",
			CheckID: structs.CheckID{
				ID:             "check1",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			Session:        session1,
			EnterpriseMeta: entMeta,
		}
		if actual := check.(*sessionCheck); !reflect.DeepEqual(actual, expectCheck) {
			t.Fatalf("expected %#v, got: %#v", expectCheck, actual)
		}
	}()
}

func TestStateStore_Session_Invalidate_DeleteNode_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(14, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Delete the node and make sure the watch fires.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteNode(15, "foo", nil); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 15 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_SessionChecks_Namespaced(t *testing.T) {
	s := testStateStore(t)

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test node with a node check
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	if err := s.EnsureNode(12, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create api service and check in product namespace
	svc := &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureService(13, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Attempting to create session tied to check that doesn't exist yet should fail
	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID:        "api",
				Namespace: entMeta.Namespace,
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(14, session); err == nil {
		t.Fatalf("should not be able to attach session to non-existing check")
	}

	check := &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(15, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Once check exists, creation should pass
	if err := s.SessionCreate(16, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Session in default namespace should not have been invalidated
	idx, s1, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if idx != 16 {
		t.Fatalf("bad index: %d", idx)
	}
	require.Equal(t, session, s1)
}

func TestStateStore_Session_Invalidate_Duplicate_Namespaced(t *testing.T) {
	s := testStateStore(t)
	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)
	// Set up our test node.
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	if err := s.EnsureNode(11, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	// Create api service and check in product namespace
	svc := &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureService(12, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}
	check := &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		ServiceName:    "api",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(13, check); err != nil {
		t.Fatalf("err: %v", err)
	}
	// Create identical service and check in default namespace
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	svc = &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: defaultMeta,
	}
	if err := s.EnsureService(14, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}
	check = &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		ServiceName:    "api",
		Notes:          "duplicate",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(15, check); err != nil {
		t.Fatalf("err: %v", err)
	}
	// Tie session to check in product namespace
	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID:        "api",
				Namespace: entMeta.Namespace,
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(16, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	// Deleting the service in default namespace should not affect the session
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteService(17, "foo", "api", &defaultMeta); err != nil {
		t.Fatalf("err: %v", err)
	}
	if watchFired(ws) {
		t.Fatalf("bad")
	}
	idx, s1, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s1 == nil {
		t.Fatalf("session should not be invalidated")
	}
	if idx != 16 {
		t.Fatalf("bad index: %d", idx)
	}
	// Delete the service in correct namespace and session should be invalidated
	ws = memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteService(18, "foo", "api", &entMeta); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}
	idx, s1, err = s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s1 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 18 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_Session_Invalidate_DuplicateSession_Namespaced(t *testing.T) {
	s := testStateStore(t)

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test node with a node check
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	if err := s.EnsureNode(12, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	check := &structs.HealthCheck{
		Node:    "foo",
		CheckID: "bar",
		Status:  api.HealthPassing,
	}
	if err := s.EnsureCheck(13, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create api service and check in product namespace
	svc := &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureService(14, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	check = &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(15, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Tie session in product namespace to check in same namespace
	sid := testUUID()
	session := &structs.Session{
		ID:   sid,
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID:        "api",
				Namespace: entMeta.Namespace,
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(16, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Tie a session in default namespace to node check
	session = &structs.Session{
		ID:             sid,
		Node:           "foo",
		NodeChecks:     []string{"bar"},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	}
	if err := s.SessionCreate(17, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Delete the service in product namespace and session should be invalidated
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteService(18, "foo", "api", &entMeta); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	idx, s1, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s1 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 18 {
		t.Fatalf("bad index: %d", idx)
	}

	// Session in default namespace should not have been invalidated
	idx, s1, err = s.SessionGet(nil, session.ID, structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s1 == nil {
		t.Fatalf("session should not be invalidated")
	}
	if idx != 17 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_Session_Invalidate_Critical_NodeCheck_Namespaced(t *testing.T) {
	s := testStateStore(t)

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(2, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	check := &structs.HealthCheck{
		Node:    "foo",
		CheckID: "bar",
		Status:  api.HealthPassing,
	}
	if err := s.EnsureCheck(4, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		NodeChecks:     []string{"bar"},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(5, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	check.Status = api.HealthCritical
	if err := s.EnsureCheck(6, check); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Namespaced session should be deleted
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_Session_Invalidate_Critical_ServiceCheck_Namespaced(t *testing.T) {
	s := testStateStore(t)

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(2, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create api service and check in default namespace
	svc := &structs.NodeService{
		ID:      "api",
		Service: "api",
		Tags:    nil,
		Address: "",
		Port:    5000,
	}
	if err := s.EnsureService(4, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	check := &structs.HealthCheck{
		Node:      "foo",
		CheckID:   "api",
		Name:      "Can connect",
		Status:    api.HealthPassing,
		ServiceID: "api",
	}
	if err := s.EnsureCheck(5, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create session in different namespace
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID:        "api",
				Namespace: pbnamespace.DefaultName,
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check in default namespace and check in product namespace should be invalidated
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	check.Status = api.HealthCritical
	if err := s.EnsureCheck(7, check); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_Session_Invalidate_DeleteCheck_Namespaced(t *testing.T) {
	s := testStateStore(t)

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(2, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create api service and check in default namespace
	svc := &structs.NodeService{
		ID:      "api",
		Service: "api",
		Tags:    nil,
		Address: "",
		Port:    5000,
	}
	if err := s.EnsureService(4, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	check := &structs.HealthCheck{
		Node:      "foo",
		CheckID:   "api",
		Name:      "Can connect",
		Status:    api.HealthPassing,
		ServiceID: "api",
	}
	if err := s.EnsureCheck(5, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create session in different namespace
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID:        "api",
				Namespace: pbnamespace.DefaultName,
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check in default namespace and check in product namespace should be invalidated
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if err := s.DeleteCheck(7, check.Node, check.CheckID, structs.DefaultEnterpriseMetaInDefaultPartition()); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// Manually make sure the session checks mapping is clear.
	tx := s.db.Txn(false)
	mapping, err := tx.First(tableSessionChecks, indexSession, Query{session.ID, entMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if mapping != nil {
		t.Fatalf("unexpected session check")
	}
	tx.Abort()
}

func TestStateStore_Session_Invalidate_DeleteService_Namespaced(t *testing.T) {
	s := testStateStore(t)

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(2, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create api service and check in default namespace
	svc := &structs.NodeService{
		ID:      "api",
		Service: "api",
		Tags:    nil,
		Address: "",
		Port:    5000,
	}
	if err := s.EnsureService(4, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	check := &structs.HealthCheck{
		Node:      "foo",
		CheckID:   "api",
		Name:      "Can connect",
		Status:    api.HealthPassing,
		ServiceID: "api",
	}
	if err := s.EnsureCheck(5, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create session in different namespace
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID:        "api",
				Namespace: pbnamespace.DefaultName,
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check in default namespace and check in product namespace should be invalidated
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if err := s.DeleteService(7, "foo", "api", structs.DefaultEnterpriseMetaInDefaultPartition()); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// Manually make sure the session checks mapping is clear.
	tx := s.db.Txn(false)
	mapping, err := tx.First(tableSessionChecks, indexSession, Query{session.ID, entMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if mapping != nil {
		t.Fatalf("unexpected session check")
	}
	tx.Abort()
}

func TestStateStore_Session_Invalidate_Key_Unlock_Behavior_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		LockDelay:      50 * time.Millisecond,
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(4, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Lock a key with the session.
	d := &structs.DirEntry{
		Key:            "/foo",
		Flags:          42,
		Value:          []byte("test"),
		Session:        session.ID,
		EnterpriseMeta: entMeta,
	}
	ok, err := s.KVSLock(5, d)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !ok {
		t.Fatalf("unexpected fail")
	}

	// Delete the node and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteNode(6, "foo", nil); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should be unlocked.
	idx, d2, err := s.KVSGet(nil, "/foo", &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if d2.ModifyIndex != 6 {
		t.Fatalf("bad index: %v", d2.ModifyIndex)
	}
	if d2.LockIndex != 1 {
		t.Fatalf("bad: %v", *d2)
	}
	if d2.Session != "" {
		t.Fatalf("bad: %v", *d2)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should have a lock delay.
	expires := s.KVSLockDelay("/foo", &entMeta)
	if expires.Before(time.Now().Add(30 * time.Millisecond)) {
		t.Fatalf("Bad: %v", expires)
	}
}

func TestStateStore_Session_Invalidate_Key_Delete_Behavior_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		LockDelay:      50 * time.Millisecond,
		Behavior:       structs.SessionKeysDelete,
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(4, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Lock a key with the session.
	d := &structs.DirEntry{
		Key:            "/bar",
		Flags:          42,
		Value:          []byte("test"),
		Session:        session.ID,
		EnterpriseMeta: entMeta,
	}
	ok, err := s.KVSLock(5, d)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !ok {
		t.Fatalf("unexpected fail")
	}

	// Delete the node and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteNode(6, "foo", nil); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should be deleted.
	idx, d2, err := s.KVSGet(nil, "/bar", &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if d2 != nil {
		t.Fatalf("unexpected deleted key")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should have a lock delay.
	expires := s.KVSLockDelay("/bar", &entMeta)
	if expires.Before(time.Now().Add(30 * time.Millisecond)) {
		t.Fatalf("Bad: %v", expires)
	}
}

func TestStateStore_Session_Invalidate_PreparedQuery_Delete_Namespaced(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom namespaces before associating new sessions
	err := s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up our test environment.
	testRegisterNode(t, s, 1, "foo")
	testRegisterService(t, s, 2, "foo", "redis")

	// Should not be able to attach a session outside of the default namespace to a prepared query
	entMeta := structs.EnterpriseMeta{Namespace: "product"}
	badSession := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(3, badSession); err != nil {
		t.Fatalf("err: %v", err)
	}
	query := &structs.PreparedQuery{
		ID:      testUUID(),
		Session: badSession.ID,
		Service: structs.ServiceQuery{
			Service: "redis",
		},
	}
	err = s.PreparedQuerySet(4, query)
	if err == nil || !strings.Contains(err.Error(), "invalid session") {
		t.Fatalf("expected invalid session due to non-default namespace, got: %#v", err)
	}

	// Session in default namespace should succeed
	entMeta = *structs.DefaultEnterpriseMetaInDefaultPartition()
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(3, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	query = &structs.PreparedQuery{
		ID:      testUUID(),
		Session: session.ID,
		Service: structs.ServiceQuery{
			Service: "redis",
		},
	}
	if err = s.PreparedQuerySet(4, query); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the session and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.SessionDestroy(5, session.ID, &entMeta); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Make sure the session is gone.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// Make sure the query is gone and the index is updated.
	idx, q2, err := s.PreparedQueryGet(nil, query.ID)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if q2 != nil {
		t.Fatalf("bad: %v", q2)
	}
}

// If no partition is provided, the default partition should be injected
func TestStateStore_SessionCreate_DefaultPartition(t *testing.T) {
	s := testStateStore(t)
	err := s.writeTestEntMeta()
	require.NoError(t, err)
	// Session with invalid partition should not be created
	testRegisterNodeWithPartition(t, s, 1, "node1", "dne")
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: structs.EnterpriseMeta{Partition: "dne"},
	}
	err = s.SessionCreate(2, sess)
	require.Errorf(t, err, "failed inserting session")

	// Valid session is able to register
	testRegisterNode(t, s, 1, "node1")
	sess = &structs.Session{
		ID:   testUUID(),
		Node: "node1",
	}
	err = s.SessionCreate(2, sess)
	if err != nil {
		t.Fatalf("err creating session: %s", err)
	}

	// Retrieve the session again
	_, session, err := s.SessionGet(nil, sess.ID, structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err getting session: %s", err)
	}

	// Ensure the session looks correct and default partition was inferred
	expect := &structs.Session{
		ID:       sess.ID,
		Behavior: structs.SessionKeysRelease,
		Node:     "node1",
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 2,
		},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	}
	assert.Equal(t, session, expect)
}

func TestStateStore_SessionCreateGet_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Valid session is able to register
	testRegisterNodeWithPartition(t, s, 1, "node1", "product")
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: structs.EnterpriseMeta{Partition: "product"},
	}
	err = s.SessionCreate(2, sess)
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	// Retrieve the session again
	idx, session, err := s.SessionGet(nil, sess.ID, &structs.EnterpriseMeta{Partition: "product"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Ensure the session looks correct
	expect := &structs.Session{
		ID:       sess.ID,
		Behavior: structs.SessionKeysRelease,
		Node:     "node1",
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 2,
		},
		EnterpriseMeta: structs.EnterpriseMeta{Partition: "product", Namespace: pbnamespace.DefaultName},
	}
	assert.Equal(t, expect, session)
}

func TestStateStore_SessionCreateGet_Full_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	prodMeta := structs.EnterpriseMeta{Partition: "product", Namespace: pbnamespace.DefaultName}

	// SessionGet returns nil if the session doesn't exist
	ws := memdb.NewWatchSet()
	idx, session, err := s.SessionGet(ws, testUUID(), structs.DefaultEnterpriseMetaInDefaultPartition())
	require.Nil(t, session)
	require.NoError(t, err)

	if idx != 0 {
		t.Fatalf("bad index: %d", idx)
	}

	// Valid session is able to register
	testRegisterNodeWithPartition(t, s, 1, "node1", prodMeta.Partition)
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: prodMeta,
	}
	if err := s.SessionCreate(2, sess); err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx := s.maxIndex(partitionedAndNamespacedIndexEntryName(tableSessions, &sess.EnterpriseMeta)); idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Retrieve the session again
	ws = memdb.NewWatchSet()
	idx, session, err = s.SessionGet(ws, sess.ID, &prodMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Ensure the session looks correct and was assigned the
	// proper default value for session behavior.
	expect := &structs.Session{
		ID:             sess.ID,
		Behavior:       structs.SessionKeysRelease,
		Node:           "node1",
		EnterpriseMeta: prodMeta,
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 2,
		},
	}
	assert.Equal(t, expect, session)

	// Registering with a non-existent check is disallowed
	sess = &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		Checks:         []types.CheckID{"check1"},
		EnterpriseMeta: prodMeta,
	}
	err = s.SessionCreate(3, sess)
	if err == nil || !strings.Contains(err.Error(), "Missing check") {
		t.Fatalf("expected missing check error, got: %#v", err)
	}

	// Registering with a healthy check succeeds (doesn't hit the watch since
	// we are looking at the old session).
	testRegisterCheckWithPartition(t, s, 4, "node1", "", "check1", api.HealthPassing, prodMeta.Partition)
	if err := s.SessionCreate(5, sess); err != nil {
		t.Fatalf("err: %s", err)
	}
	if watchFired(ws) {
		t.Fatalf("bad")
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	// Check mappings were inserted
	{
		check, err := tx.First(tableSessionChecks, indexSession, Query{sess.ID, prodMeta})
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if check == nil {
			t.Fatalf("missing session check")
		}
		expectCheck := &sessionCheck{
			Node: "node1",
			CheckID: structs.CheckID{
				ID:             "check1",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(prodMeta.Partition),
			},
			Session:        sess.ID,
			EnterpriseMeta: prodMeta,
		}
		if actual := check.(*sessionCheck); !reflect.DeepEqual(actual, expectCheck) {
			t.Fatalf("expected %#v, got: %#v", expectCheck, actual)
		}
	}

	// Register a session against two checks.
	testRegisterCheckWithPartition(t, s, 5, "node1", "", "check2", api.HealthPassing, prodMeta.Partition)
	sess2 := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		Checks:         []types.CheckID{"check1", "check2"},
		EnterpriseMeta: prodMeta,
	}
	if err := s.SessionCreate(6, sess2); err != nil {
		t.Fatalf("err: %s", err)
	}

	checks, err := tx.Get(tableSessionChecks, indexSession, Query{sess2.ID, prodMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	for i, check := 0, checks.Next(); check != nil; i, check = i+1, checks.Next() {
		expectCheck := &sessionCheck{
			Node: "node1",
			CheckID: structs.CheckID{
				ID:             types.CheckID(fmt.Sprintf("check%d", i+1)),
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
			Session:        sess2.ID,
			EnterpriseMeta: prodMeta,
		}
		if actual := check.(*sessionCheck); !reflect.DeepEqual(actual, expectCheck) {
			t.Fatalf("expected %#v, got: %#v", expectCheck, actual)
		}
	}
}

func TestStateStore_SessionList_SinglePartition(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Listing when no sessions exist returns nil
	ws := memdb.NewWatchSet()
	idx, res, err := s.SessionList(ws, &structs.EnterpriseMeta{Partition: "product"})
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Register some nodes
	testRegisterNodeWithPartition(t, s, 1, "node1", "product")
	testRegisterNodeWithPartition(t, s, 2, "node2", "product")
	testRegisterNodeWithPartition(t, s, 3, "node3", "product")

	entMeta := structs.EnterpriseMeta{Partition: "product"}

	// Create some sessions in the state store
	sessions := structs.Sessions{
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: entMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysRelease,
			EnterpriseMeta: entMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node3",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: entMeta,
		},
	}
	for i, session := range sessions {
		if err := s.SessionCreate(uint64(4+i), session); err != nil {
			t.Fatalf("err: %s", err)
		}
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// List out all of the sessions within one partition
	idx, sessionList, err := s.SessionList(nil, &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}
	sessionMap := make(map[string]*structs.Session)
	for _, session := range sessionList {
		sessionMap[session.ID] = session
	}

	for _, expect := range sessions {
		assert.Equal(t, expect, sessionMap[expect.ID])
	}

	// There should not be any sessions in the default partition
	_, sessionList, err = s.SessionList(nil, structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(sessionList) != 0 {
		t.Fatalf("there should not be any sessions in the default partition")
	}
}

func TestStateStore_SessionList_AllPartitions(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "teamA",
	})
	require.NoError(t, err)

	// Create custom partitions before associating new sessions
	err = s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "teamB",
	})
	require.NoError(t, err)

	// Register some nodes
	testRegisterNodeWithPartition(t, s, 1, "node1", "teamA")
	testRegisterNodeWithPartition(t, s, 2, "node2", "teamB")
	testRegisterNodeWithPartition(t, s, 3, "node2", "teamA")
	testRegisterNodeWithPartition(t, s, 4, "node2", "")

	// Create some sessions in the state store
	sessions := structs.Sessions{
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "teamA"},
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "teamB"},
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysRelease,
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "teamA"},
		},
		&structs.Session{
			ID:       testUUID(),
			Node:     "node2",
			Behavior: structs.SessionKeysRelease,
		},
	}
	for i, session := range sessions {
		if err := s.SessionCreate(uint64(4+i), session); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	_, sessionList, err := s.SessionList(nil, &structs.EnterpriseMeta{Partition: "teamA"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	var sessionExpected []*structs.Session
	for _, session := range sessions {
		if session.Partition == "teama" {
			sessionExpected = append(sessionExpected, session)
		}
	}
	require.Len(t, sessionExpected, len(sessionList))
	assert.ElementsMatch(t, sessionExpected, sessionList)
}

func TestStateStore_SessionListAll_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "teamA",
	})
	require.NoError(t, err)

	// Create custom partitions before associating new sessions
	err = s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "teamB",
	})
	require.NoError(t, err)

	// Register some nodes
	testRegisterNodeWithPartition(t, s, 1, "node1", "teamA")
	testRegisterNodeWithPartition(t, s, 2, "node2", "teamB")
	testRegisterNodeWithPartition(t, s, 3, "node2", "teamA")
	testRegisterNodeWithPartition(t, s, 4, "node2", "")

	// Create some sessions in the state store
	sessions := structs.Sessions{
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "teamA"},
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "teamB"},
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysRelease,
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "teamA"},
		},
		&structs.Session{
			ID:       testUUID(),
			Node:     "node2",
			Behavior: structs.SessionKeysRelease,
		},
	}
	for i, session := range sessions {
		if err := s.SessionCreate(uint64(4+i), session); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	ws := memdb.NewWatchSet()
	_, sessionList, err := s.SessionListAll(ws)
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	err = s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "teamC",
	})
	require.NoError(t, err)

	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	require.Len(t, sessions, len(sessionList))
	assert.ElementsMatch(t, sessions, sessionList)
}

func TestStateStore_NodeSessions_SinglePartition(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	entMeta := structs.EnterpriseMeta{Partition: "ops"}
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: entMeta.Partition,
	})
	require.NoError(t, err)

	// Listing sessions with no results returns nil
	ws := memdb.NewWatchSet()

	idx, res, err := s.NodeSessions(ws, "node1", &structs.EnterpriseMeta{Partition: "empty"})
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Create the nodes
	testRegisterNode(t, s, 1, "node1")
	testRegisterNodeWithPartition(t, s, 1, "node1", entMeta.Partition)

	// Register some sessions with the nodes
	sessions1 := structs.Sessions{
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMeta,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMeta,
		},
	}
	sessions2 := structs.Sessions{
		{
			ID:   testUUID(),
			Node: "node1",
		},
		{
			ID:   testUUID(),
			Node: "node1",
		},
		{
			ID:   testUUID(),
			Node: "node1",
		},
	}
	for i, sess := range append(sessions1, sessions2...) {
		if err := s.SessionCreate(uint64(3+i), sess); err != nil {
			t.Fatalf("err: %s", err)
		}
	}
	if !watchFired(ws) {
		t.Fatalf("watch should have fired")
	}

	// Query all of the sessions within team A's partition
	_, res, err = s.NodeSessions(nil, "node1", &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(res) != len(sessions1) {
		t.Fatalf("expected %d sessions, got %d", len(sessions1), len(res))
	}

	// NodeSessions without a partition should be listed under the default
	_, res, err = s.NodeSessions(nil, "node1", structs.DefaultEnterpriseMetaInDefaultPartition())
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(res) != len(sessions2) {
		t.Fatalf("expected %d sessions, got %d", len(sessions1), len(res))
	}
}

func TestStateStore_NodeSessions_AllNamespaces_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "team-part",
	})
	require.NoError(t, err)
	// Create custom partitions before associating new sessions
	err = s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name:      "teamA",
		Partition: "team-part",
	}, false)
	require.NoError(t, err)

	// Create custom partitions before associating new sessions
	err = s.NamespaceWrite(3, &pbnamespace.Namespace{
		Name:      "teamB",
		Partition: "team-part",
	}, false)
	require.NoError(t, err)

	// Listing sessions with no results returns nil
	ws := memdb.NewWatchSet()

	idx, res, err := s.NodeSessions(ws, "node1", &structs.EnterpriseMeta{Partition: "empty"})
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Create the nodes
	testRegisterNodeWithPartition(t, s, 1, "node1", "team-part")

	entMetaTeamA := structs.EnterpriseMeta{Partition: "team-part", Namespace: "teamA"}
	entMetaTeamB := structs.EnterpriseMeta{Partition: "team-part", Namespace: "teamB"}

	// Register some sessions with the nodes
	sessions1 := structs.Sessions{
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamA,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamA,
		},
	}
	sessions2 := structs.Sessions{
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamB,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamB,
		},
		{
			ID:             testUUID(),
			Node:           "node1",
			EnterpriseMeta: entMetaTeamB,
		},
	}
	for i, sess := range append(sessions1, sessions2...) {
		if err := s.SessionCreate(uint64(3+i), sess); err != nil {
			t.Fatalf("err: %s", err)
		}
		if !watchFired(ws) {
			t.Fatalf("watch should have fired")
		}
	}

	// Query all of the sessions within all partitions
	_, res, err = s.NodeSessions(nil, "node1", &structs.EnterpriseMeta{Partition: "team-part", Namespace: "*"})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(res) != len(sessions1)+len(sessions2) {
		t.Fatalf("expected %d sessions, got %d", len(sessions1)+len(sessions2), len(res))
	}
}

func TestStateStore_SessionDestroy_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Register a node.
	testRegisterNodeWithPartition(t, s, 1, "node1", "product")

	// Register a new session
	entMeta := structs.EnterpriseMeta{Partition: "product"}
	sess := &structs.Session{
		ID:             testUUID(),
		Node:           "node1",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(2, sess); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Destroy the session.
	if err := s.SessionDestroy(3, sess.ID, &entMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Check that the index was updated
	if idx := s.maxIndex(partitionedAndNamespacedIndexEntryName(tableSessions, &sess.EnterpriseMeta)); idx != 3 {
		t.Fatalf("bad index: %d", idx)
	}

	// Make sure the session is really gone.
	tx := s.db.Txn(false)
	sessions, err := tx.Get(tableSessions, indexID)
	if err != nil || sessions.Next() != nil {
		t.Fatalf("session should not exist")
	}
	tx.Abort()
}

func TestStateStore_Session_Snapshot_Restore_Partitioned(t *testing.T) {
	var idx uint64 = 1

	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(idx, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Register some nodes and checks.
	idx++
	testRegisterNodeWithPartition(t, s, idx, "node1", "product")

	idx++
	testRegisterNode(t, s, idx, "node2")

	idx++
	testRegisterNode(t, s, idx, "node3")

	idx++
	testRegisterCheckWithPartition(t, s, idx, "node1", "", "check1", api.HealthPassing, "product")

	// Create some sessions in the state store.
	session1 := testUUID()
	entMeta := structs.EnterpriseMeta{Partition: pbpartition.DefaultName, Namespace: pbnamespace.DefaultName}
	prodMeta := structs.EnterpriseMeta{Partition: "product", Namespace: pbnamespace.DefaultName}
	sessions := structs.Sessions{
		&structs.Session{
			ID:             session1,
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			Checks:         []types.CheckID{"check1"},
			EnterpriseMeta: prodMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node2",
			Behavior:       structs.SessionKeysRelease,
			LockDelay:      10 * time.Second,
			EnterpriseMeta: entMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node3",
			Behavior:       structs.SessionKeysDelete,
			TTL:            "1.5s",
			EnterpriseMeta: entMeta,
		},
	}
	for _, session := range sessions {
		idx++
		if err := s.SessionCreate(idx, session); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	// Snapshot the sessions.
	snap := s.Snapshot()
	defer snap.Close()

	// Alter the real state store.
	idx++
	if err := s.SessionDestroy(idx, session1, &entMeta); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Verify the snapshot.
	if index := snap.LastIndex(); index != idx-1 {
		t.Fatalf("bad index: %d, expected %d", index, idx)
	}
	iter, err := snap.Sessions()
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	var dump structs.Sessions
	for session := iter.Next(); session != nil; session = iter.Next() {
		sess := session.(*structs.Session)
		dump = append(dump, sess)

		found := false
		for i := range sessions {
			if sess.ID == sessions[i].ID {
				if !reflect.DeepEqual(sess, sessions[i]) {
					t.Fatalf("bad: %#v", sess)
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("bad: %#v", sess)
		}
	}

	// Restore the sessions into a new state store.
	func() {
		s := testStateStore(t)
		if err := s.writeTestEntMeta(); err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		err := s.NamespaceWrite(1, &pbnamespace.Namespace{
			Name: "product",
		}, false)
		require.NoError(t, err)

		restore := s.Restore()
		for _, session := range dump {
			if err := restore.Session(session); err != nil {
				t.Fatalf("err: %s", err)
			}
		}
		restore.Commit()

		// Read the restored sessions back out and verify that they
		// match.
		index, res, err := s.SessionList(nil, &entMeta)
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if index != idx-1 {
			t.Fatalf("bad index: %d, expected: %d", index, idx-1)
		}
		for _, sess := range res {
			found := false
			for i := range sessions {
				if sess.ID == sessions[i].ID {
					if !reflect.DeepEqual(sess, sessions[i]) {
						t.Fatalf("bad: %#v", sess)
					}
					found = true
				}
			}
			if !found {
				t.Fatalf("bad: %#v", sess)
			}
		}

		// Check that the index was updated.
		if index := s.maxIndex("sessions"); index != idx-1 {
			t.Fatalf("bad index: %d", index)
		}

		// Manually verify that the session check mapping got restored.
		tx := s.db.Txn(false)
		defer tx.Abort()

		check, err := tx.First(tableSessionChecks, indexSession, Query{session1, entMeta})
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if check == nil {
			t.Fatalf("missing session check")
		}
		expectCheck := &sessionCheck{
			Node: "node1",
			CheckID: structs.CheckID{
				ID:             "check1",
				EnterpriseMeta: prodMeta,
			},
			Session:        session1,
			EnterpriseMeta: prodMeta,
		}
		if actual := check.(*sessionCheck); !reflect.DeepEqual(actual, expectCheck) {
			t.Fatalf("expected %#v, got: %#v", expectCheck, actual)
		}
	}()
}

func TestStateStore_Session_Invalidate_DeleteNode_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Partition: "product"}
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(14, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Delete the node and make sure the watch fires.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteNode(15, "foo", &entMeta); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 15 {
		t.Fatalf("bad index: %d", idx)
	}
}
func TestStateStore_SessionChecks_Partitioned(t *testing.T) {
	s := testStateStore(t)

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test node with a node check
	entMeta := structs.EnterpriseMeta{Partition: "product"}
	if err := s.EnsureNode(12, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create api service and check in product partition
	svc := &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureService(13, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Attempting to create session tied to check that doesn't exist yet should fail
	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID: "api",
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(14, session); err == nil {
		t.Fatalf("should not be able to attach session to non-existing check")
	}

	check := &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(15, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Once check exists, creation should pass
	if err := s.SessionCreate(16, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Session in default partition should not have been invalidated
	idx, s1, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if idx != 16 {
		t.Fatalf("bad index: %d", idx)
	}
	require.Equal(t, session, s1)
}

func TestStateStore_Session_Invalidate_Critical_NodeCheck_Partitioned(t *testing.T) {
	s := testStateStore(t)

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(2, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	entMeta := structs.EnterpriseMeta{Partition: "product"}
	check := &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "bar",
		Status:         api.HealthPassing,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(4, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		NodeChecks:     []string{"bar"},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(5, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	check.Status = api.HealthCritical
	if err := s.EnsureCheck(6, check); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Partitioned session should be deleted
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_Session_Invalidate_Critical_ServiceCheck_Partitioned(t *testing.T) {
	s := testStateStore(t)

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(2, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Partition: "product"}
	svc := &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureService(4, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	check := &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(5, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID: "api",
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check in default partition and check in product partition should be invalidated
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	check.Status = api.HealthCritical
	if err := s.EnsureCheck(7, check); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}
}

func TestStateStore_Session_Invalidate_DeleteCheck_Partitioned(t *testing.T) {
	s := testStateStore(t)

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(2, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Partition: "product"}
	svc := &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureService(4, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	check := &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(5, check); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create session in different partition

	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID: "api",
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check in default partition and check in product partition should be invalidated
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if err := s.DeleteCheck(7, check.Node, check.CheckID, structs.DefaultEnterpriseMetaInPartition("product")); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// Manually make sure the session checks mapping is clear.
	tx := s.db.Txn(false)
	mapping, err := tx.First(tableSessionChecks, indexSession, Query{session.ID, entMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if mapping != nil {
		t.Fatalf("unexpected session check")
	}
	tx.Abort()
}

func TestStateStore_Session_Invalidate_DeleteService_Partitioned(t *testing.T) {
	s := testStateStore(t)

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(2, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Partition: "product"}
	svc := &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Tags:           nil,
		Address:        "",
		Port:           5000,
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureService(4, "foo", svc); err != nil {
		t.Fatalf("err: %v", err)
	}

	check := &structs.HealthCheck{
		Node:           "foo",
		CheckID:        "api",
		Name:           "Can connect",
		Status:         api.HealthPassing,
		ServiceID:      "api",
		EnterpriseMeta: entMeta,
	}
	if err := s.EnsureCheck(5, check); err != nil {
		t.Fatalf("err: %v", err)
	}
	session := &structs.Session{
		ID:   testUUID(),
		Node: "foo",
		ServiceChecks: []structs.ServiceCheck{
			{
				ID: "api",
			},
		},
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(6, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the check in default partition and check in product partition should be invalidated
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if err := s.DeleteService(7, "foo", "api", structs.DefaultEnterpriseMetaInPartition(entMeta.Partition)); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 7 {
		t.Fatalf("bad index: %d", idx)
	}

	// Manually make sure the session checks mapping is clear.
	tx := s.db.Txn(false)
	mapping, err := tx.First(tableSessionChecks, indexSession, Query{session.ID, entMeta})
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if mapping != nil {
		t.Fatalf("unexpected session check")
	}
	tx.Abort()
}

func TestStateStore_Session_Invalidate_Key_Unlock_Behavior_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Partition: "product"}
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		LockDelay:      50 * time.Millisecond,
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(4, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Lock a key with the session.
	d := &structs.DirEntry{
		Key:            "/foo",
		Flags:          42,
		Value:          []byte("test"),
		Session:        session.ID,
		EnterpriseMeta: entMeta,
	}
	ok, err := s.KVSLock(5, d)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !ok {
		t.Fatalf("unexpected fail")
	}

	// Delete the node and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteNode(6, "foo", structs.DefaultEnterpriseMetaInPartition(entMeta.Partition)); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should be unlocked.
	idx, d2, err := s.KVSGet(nil, "/foo", &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if d2.ModifyIndex != 6 {
		t.Fatalf("bad index: %v", d2.ModifyIndex)
	}
	if d2.LockIndex != 1 {
		t.Fatalf("bad: %v", *d2)
	}
	if d2.Session != "" {
		t.Fatalf("bad: %v", *d2)
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should have a lock delay.
	expires := s.KVSLockDelay("/foo", &entMeta)
	if expires.Before(time.Now().Add(30 * time.Millisecond)) {
		t.Fatalf("Bad: %v", expires)
	}
}

func TestStateStore_Session_Invalidate_Key_Delete_Behavior_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	if err := s.EnsureNode(3, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "product"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	entMeta := structs.EnterpriseMeta{Partition: "product"}
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		LockDelay:      50 * time.Millisecond,
		Behavior:       structs.SessionKeysDelete,
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(4, session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Lock a key with the session.
	d := &structs.DirEntry{
		Key:            "/bar",
		Flags:          42,
		Value:          []byte("test"),
		Session:        session.ID,
		EnterpriseMeta: entMeta,
	}
	ok, err := s.KVSLock(5, d)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !ok {
		t.Fatalf("unexpected fail")
	}

	// Delete the node and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.DeleteNode(6, "foo", structs.DefaultEnterpriseMetaInPartition(entMeta.Partition)); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Lookup by ID, should be nil.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should be deleted.
	idx, d2, err := s.KVSGet(nil, "/bar", &entMeta)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if d2 != nil {
		t.Fatalf("unexpected deleted key")
	}
	if idx != 6 {
		t.Fatalf("bad index: %d", idx)
	}

	// Key should have a lock delay.
	expires := s.KVSLockDelay("/bar", &entMeta)
	if expires.Before(time.Now().Add(30 * time.Millisecond)) {
		t.Fatalf("Bad: %v", expires)
	}
}

func TestStateStore_Session_Invalidate_PreparedQuery_Delete_Partitioned(t *testing.T) {
	s := testStateStore(t)
	if err := s.writeTestEntMeta(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}

	// Create custom partitions before associating new sessions
	err := s.PartitionWrite(3, &pbpartition.AdminPartition{
		Name: "product",
	})
	require.NoError(t, err)

	// Set up our test environment.
	testRegisterNodeWithPartition(t, s, 1, "foo", "product")
	testRegisterNodeWithPartition(t, s, 1, "foo", "")

	// Should not be able to attach a session outside of the default partition to a prepared query
	entMeta := structs.EnterpriseMeta{Partition: "product"}
	badSession := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(3, badSession); err != nil {
		t.Fatalf("err: %v", err)
	}
	query := &structs.PreparedQuery{
		ID:      testUUID(),
		Session: badSession.ID,
		Service: structs.ServiceQuery{
			Service: "redis",
		},
	}
	err = s.PreparedQuerySet(4, query)
	if err == nil || !strings.Contains(err.Error(), "invalid session") {
		t.Fatalf("expected invalid session due to non-default partition, got: %#v", err)
	}

	// Session in default partition should succeed
	entMeta = *structs.DefaultEnterpriseMetaInDefaultPartition()
	session := &structs.Session{
		ID:             testUUID(),
		Node:           "foo",
		EnterpriseMeta: entMeta,
	}
	if err := s.SessionCreate(3, session); err != nil {
		t.Fatalf("err: %v", err)
	}
	query = &structs.PreparedQuery{
		ID:      testUUID(),
		Session: session.ID,
		Service: structs.ServiceQuery{
			Service: "redis",
		},
	}
	if err = s.PreparedQuerySet(4, query); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Invalidate the session and make sure the watches fire.
	ws := memdb.NewWatchSet()
	_, _, err = s.SessionGet(ws, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := s.SessionDestroy(5, session.ID, &entMeta); err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Make sure the session is gone.
	idx, s2, err := s.SessionGet(nil, session.ID, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s2 != nil {
		t.Fatalf("session should be invalidated")
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}

	// Make sure the query is gone and the index is updated.
	idx, q2, err := s.PreparedQueryGet(nil, query.ID)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 5 {
		t.Fatalf("bad index: %d", idx)
	}
	if q2 != nil {
		t.Fatalf("bad: %v", q2)
	}
}
