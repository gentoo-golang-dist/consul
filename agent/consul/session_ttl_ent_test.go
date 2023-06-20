//go:build consulent
// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/private/pbpartition"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
)

func TestInitializeSessionTimersInPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	state := s1.fsm.State()
	// Create custom partitions before associating new sessions
	err := state.PartitionWrite(1, &pbpartition.Partition{
		Name: "teamA",
	})
	require.NoError(t, err)

	err = state.PartitionWrite(1, &pbpartition.Partition{
		Name: "teamB",
	})
	require.NoError(t, err)

	if err := state.EnsureNode(2, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "teamA"}); err != nil {
		t.Fatalf("err: %s", err)
	}
	if err := state.EnsureNode(2, &structs.Node{Node: "foo", Address: "127.0.0.1", Partition: "teamB"}); err != nil {
		t.Fatalf("err: %s", err)
	}
	sessionA := &structs.Session{
		ID:   generateUUID(),
		Node: "foo",
		TTL:  "10s",
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "teamA",
			Namespace: "default",
		},
	}
	sessionB := &structs.Session{
		ID:   generateUUID(),
		Node: "foo",
		TTL:  "10s",
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: "teamB",
			Namespace: "default",
		},
	}
	if err := state.SessionCreate(100, sessionA); err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := state.SessionCreate(100, sessionB); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Reset the session timers
	err = s1.initializeSessionTimers()
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Check that we have a timer
	if s1.sessionTimers.Get(sessionA.ID) == nil {
		t.Fatalf("missing session timer")
	}
	if s1.sessionTimers.Get(sessionB.ID) == nil {
		t.Fatalf("missing session timer")
	}
}
