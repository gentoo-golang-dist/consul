// +build consulent

package consul

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"

	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestLeader_CreateDefaultNamespace(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Build = "1.7.0"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	_, ns, err := s1.fsm.State().NamespaceRead(nil, pbnamespace.DefaultName)

	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, pbnamespace.DefaultName, ns.Name)
	require.Nil(t, ns.ACLs)
}

func TestReplication_Namespaces(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.7.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	client := rpcClient(t, s1)
	defer client.Close()

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.Build = "1.7.0"
		c.PrimaryDatacenter = "dc1"
		c.NamespaceReplicationRate = 100
		c.NamespaceReplicationBurst = 100
		c.NamespaceReplicationApplyLimit = 1000000
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	testrpc.WaitForLeader(t, s2.RPC, "dc2")
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	// Create some new configuration entries
	for i := 0; i < 50; i++ {
		arg := pbnamespace.NamespaceWriteRequest{
			TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Namespace: pbnamespace.Namespace{
				Name: fmt.Sprintf("ns-%d", i),
			},
		}

		out := pbnamespace.Namespace{}
		require.NoError(t, s1.RPC("Namespace.Write", &arg, &out))
	}

	checkSame := func(t *retry.R, expectedNamespaces int) error {
		_, remote, err := s1.fsm.State().NamespaceList(nil)
		require.NoError(t, err)
		_, local, err := s2.fsm.State().NamespaceList(nil)
		require.NoError(t, err)

		require.Len(t, local, expectedNamespaces)
		require.Len(t, remote, expectedNamespaces)
		for i, ns := range remote {
			require.Equal(t, ns.Name, local[i].Name)
			require.Equal(t, ns.Description, local[i].Description)
		}
		return nil
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		// default + 50 we just created
		checkSame(r, 51)
	})

	// Update those namespaces
	for i := 0; i < 50; i++ {
		arg := pbnamespace.NamespaceWriteRequest{
			TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Namespace: pbnamespace.Namespace{
				Name:        fmt.Sprintf("ns-%d", i),
				Description: fmt.Sprintf("ns-%d-desc", i),
			},
		}

		out := pbnamespace.Namespace{}
		require.NoError(t, s1.RPC("Namespace.Write", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		// default + 50 we created
		checkSame(r, 51)
	})

	// stop deferred deletion in the secondary
	s2.stopNamespaceDeferredDeletion()

	// delete the namespaces
	for i := 0; i < 50; i++ {
		arg := pbnamespace.NamespaceDeleteRequest{
			TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Name:             fmt.Sprintf("ns-%d", i),
		}

		var out struct{}
		require.NoError(t, s1.RPC("Namespace.Delete", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r, 51)
		_, local, err := s2.fsm.State().NamespaceList(nil)
		require.NoError(r, err)
		deletedCount := 0
		for _, ns := range local {
			if !ns.IsActive() {
				deletedCount++
			}
		}
		require.Equal(r, 50, deletedCount)
	})

	s2.startNamespaceDeferredDeletion()

	retry.Run(t, func(r *retry.R) {
		// all the deleted namespaces should be removed
		checkSame(r, 1)
	})
}

func TestKVSessionDeletion_Namespaces(t *testing.T) {
	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.7.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")

	store := s1.fsm.State()

	err := store.NamespaceWrite(42, &pbnamespace.Namespace{Name: "foo"}, false)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	entries := []structs.DirEntry{
		{
			Key:            "foo/bar",
			Value:          []byte("abc"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:            "foo/bar/zop",
			Value:          []byte("def"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:   "foo/bar",
			Value: []byte("ged"),
		},
		{
			Key:   "other/value",
			Value: []byte("asd"),
		},
		{
			Key:            "zip/zop",
			Value:          []byte("rqe"),
			EnterpriseMeta: fooMeta,
		},
	}

	var idx uint64
	for i := 0; i < len(entries); i++ {
		idx++
		if err := store.KVSSet(idx, &entries[i]); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	// Delete some entries to create tombstones
	idx++
	if err := s1.fsm.State().KVSDelete(idx, "other/value", nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	idx++
	if err := s1.fsm.State().KVSDelete(idx, "foo/bar/zop", &fooMeta); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create some sessions
	node := &structs.Node{Node: "node1"}
	if err := store.EnsureNode(idx, node); err != nil {
		t.Fatalf("err: %s", err)
	}

	session1 := testUUID()
	sessions := structs.Sessions{
		&structs.Session{
			ID:       session1,
			Node:     "node1",
			Behavior: structs.SessionKeysDelete,
			TTL:      "1.5s",
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: fooMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysRelease,
			LockDelay:      10 * time.Second,
			EnterpriseMeta: fooMeta,
		},
	}
	for i := 0; i < len(sessions); i++ {
		idx++
		if err := store.SessionCreate(idx, sessions[i]); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	limiter := rate.NewLimiter(s1.config.NamespaceDeletionApplyRate, int(s1.config.NamespaceDeletionApplyRate))

	// Delete the KV entries
	if err := s1.deleteNamespacedKVS(context.Background(), limiter, fooMeta.Namespace); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		_, ents, err := store.KVSList(nil, "", &fooMeta)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if len(ents) != 0 {
			r.Fatalf("expected no entries in foo ns")
		}

		index, ents, err := store.KVSList(nil, "", nil)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		// Should not pickup tombstone index (7), since Tombstones should get reaped during ns delete
		if index != 6 {
			r.Fatalf("should have gotten table index 6 from KVSList, got %d", index)
		}
		if len(ents) != 1 {
			r.Fatalf("no entries should have been deleted from default ns")
		}
		if ents[0].Key != "foo/bar" {
			r.Fatalf("wrong session found in default ns, expected %s, got %s", session1, ents[0].Key)
		}
	})

	// Delete the sessions next
	if err := s1.deleteNamespacedSessions(context.Background(), limiter, fooMeta.Namespace); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		_, sessions, err := store.SessionList(nil, &fooMeta)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if len(sessions) != 0 {
			r.Fatalf("expected no sessions in foo ns")
		}

		_, sessions, err = store.SessionList(nil, nil)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if len(sessions) != 1 {
			r.Fatalf("no sessions should have been deleted from default ns")
		}
		if sessions[0].ID != session1 {
			r.Fatalf("wrong session found in default ns, expected %s, got %s", session1, sessions[0].ID)
		}
	})
}

func testUUID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Errorf("failed to read random bytes: %v", err))
	}

	return fmt.Sprintf("%08x-%04x-%04x-%04x-%12x",
		buf[0:4],
		buf[4:6],
		buf[6:8],
		buf[8:10],
		buf[10:16])
}
