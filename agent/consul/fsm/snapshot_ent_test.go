package fsm

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
)

func TestFSM_SnapshotRestore_Ent(t *testing.T) {
	t.Parallel()
	fsm, err := New(nil, os.Stderr)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Add some state
	area := structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
	}
	if err := fsm.state.AreaSet(15, &area); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Snapshot
	snap, err := fsm.Snapshot()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer snap.Release()

	// Persist
	buf := bytes.NewBuffer(nil)
	sink := &MockSink{buf, false}
	if err := snap.Persist(sink); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Try to restore on a new FSM
	fsm2, err := New(nil, os.Stderr)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Do a restore
	if err := fsm2.Restore(sink); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Verify areas are restored.
	_, areas, err := fsm2.state.AreaList(nil)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if len(areas) != 1 {
		t.Fatalf("bad: %#v", areas)
	}
	if !reflect.DeepEqual(areas[0], &area) {
		t.Fatalf("bad: %#v", areas[0])
	}

	// Snapshot
	snap, err = fsm2.Snapshot()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer snap.Release()

	// Persist
	buf = bytes.NewBuffer(nil)
	sink = &MockSink{buf, false}
	if err := snap.Persist(sink); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Try to restore on the old FSM and make sure it abandons the old state
	// store.
	abandonCh := fsm.state.AbandonCh()
	if err := fsm.Restore(sink); err != nil {
		t.Fatalf("err: %v", err)
	}
	select {
	case <-abandonCh:
	default:
		t.Fatalf("bad")
	}
}
