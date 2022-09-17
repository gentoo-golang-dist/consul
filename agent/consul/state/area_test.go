//go:build consulent
// +build consulent

package state

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/go-memdb"
)

func TestStateStore_AreaSetUpdateGet(t *testing.T) {
	s := testStateStore(t)

	// Query with no areas.
	ws := memdb.NewWatchSet()
	idx, res, err := s.AreaGet(ws, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Inserting an area with empty ID is disallowed.
	err = s.AreaSet(1, &structs.Area{})
	if err == nil || !strings.Contains(err.Error(), "missing area ID") {
		t.Fatalf("err: %v", err)
	}
	if watchFired(ws) {
		t.Fatalf("bad")
	}
	if idx := s.maxIndex("areas"); idx != 0 {
		t.Fatalf("bad index: %d", idx)
	}

	// Inserting a valid area works.
	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s.AreaSet(1, area); err != nil {
		t.Fatalf("err: %s", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Check that the index was updated.
	if idx := s.maxIndex("areas"); idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}

	// Retrieve the area again.
	ws = memdb.NewWatchSet()
	idx, result, err := s.AreaGet(ws, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 1 {
		t.Fatalf("bad index: %d", idx)
	}

	// Check that the area matches the result.
	expect := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
		RaftIndex: structs.RaftIndex{
			CreateIndex: 1,
			ModifyIndex: 1,
		},
	}
	if !reflect.DeepEqual(result, expect) {
		t.Fatalf("bad: %#v", result)
	}

	// Update a field on the area.
	area.UseTLS = true
	err = s.AreaUpdate(2, area)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}
	if idx := s.maxIndex("areas"); idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	idx, result, err = s.AreaGet(ws, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	// Check that the area has been updated.
	expect.RaftIndex.ModifyIndex = 2
	expect.UseTLS = true
	if !reflect.DeepEqual(result, expect) {
		t.Fatalf("bad: %#v", result)
	}
}

func TestStateStore_AreaList(t *testing.T) {
	s := testStateStore(t)

	// Listing when no areas exist returns nil.
	ws := memdb.NewWatchSet()
	idx, res, err := s.AreaList(ws)
	if idx != 0 || res != nil || err != nil {
		t.Fatalf("expected (0, nil, nil), got: (%d, %#v, %#v)", idx, res, err)
	}

	// Insert some areas.
	areas := structs.Areas{
		&structs.Area{
			ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
			PeerDatacenter: "dc2",
			RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
			RaftIndex: structs.RaftIndex{
				CreateIndex: 1,
				ModifyIndex: 1,
			},
		},
		&structs.Area{
			ID:             "adf4238a-882b-9ddc-4a9d-5b6758e4159e",
			PeerDatacenter: "dc3",
			RetryJoin:      []string{"127.0.0.3", "127.0.0.4"},
			RaftIndex: structs.RaftIndex{
				CreateIndex: 2,
				ModifyIndex: 2,
			},
		},
	}
	for _, area := range areas {
		if err := s.AreaSet(area.ModifyIndex, area); err != nil {
			t.Fatalf("err: %s", err)
		}
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}

	// Query the areas.
	ws = memdb.NewWatchSet()
	idx, res, err = s.AreaList(ws)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}
	if !reflect.DeepEqual(res, areas) {
		t.Fatalf("bad: %#v", res)
	}

	// Make sure the watch sees a change,
	err = s.AreaDelete(3, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !watchFired(ws) {
		t.Fatalf("bad")
	}
}

func TestStateStore_AreaDelete(t *testing.T) {
	s := testStateStore(t)

	// Calling delete on an area which doesn't exist returns nil.
	err := s.AreaDelete(1, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx := s.maxIndex("areas"); idx != 0 {
		t.Fatalf("bad index: %d", idx)
	}

	// Insert an area.
	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s.AreaSet(1, area); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Delete the area and check that the index was updated.
	if err := s.AreaDelete(2, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb"); err != nil {
		t.Fatalf("err: %s", err)
	}
	if idx := s.maxIndex("areas"); idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	// Check that the area was really deleted.
	areaID := types.AreaID("49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	result, err := tx.First("areas", "id", areaID)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	if result != nil {
		t.Fatalf("expected nil, got: %#v", result)
	}
}

func TestStateStore_Area_Snapshot_Restore(t *testing.T) {
	s := testStateStore(t)

	// Insert some areas.
	areas := structs.Areas{
		&structs.Area{
			ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
			PeerDatacenter: "dc2",
			RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
			RaftIndex: structs.RaftIndex{
				CreateIndex: 1,
				ModifyIndex: 1,
			},
		},
		&structs.Area{
			ID:             "adf4238a-882b-9ddc-4a9d-5b6758e4159e",
			PeerDatacenter: "dc3",
			RetryJoin:      []string{"127.0.0.3", "127.0.0.4"},
			RaftIndex: structs.RaftIndex{
				CreateIndex: 2,
				ModifyIndex: 2,
			},
		},
	}
	for _, area := range areas {
		if err := s.AreaSet(area.ModifyIndex, area); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	// Snapshot the areas.
	snap := s.Snapshot()
	defer snap.Close()

	// Alter the real state store.
	err := s.AreaDelete(3, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %s", err)
	}

	// Verify the snapshot.
	if idx := snap.LastIndex(); idx != 2 {
		t.Fatalf("bad index: %d", idx)
	}
	iter, err := snap.Areas()
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	var dump structs.Areas
	for area := iter.Next(); area != nil; area = iter.Next() {
		dump = append(dump, area.(*structs.Area))
	}
	if !reflect.DeepEqual(dump, areas) {
		t.Fatalf("bad: %#v", dump)
	}

	// Restore the values into a new state store.
	func() {
		s := testStateStore(t)
		restore := s.Restore()
		for _, area := range dump {
			if err := restore.Area(area); err != nil {
				t.Fatalf("err: %s", err)
			}
		}
		restore.Commit()

		// Read the restored areas back out and verify that they match.
		idx, res, err := s.AreaList(nil)
		if err != nil {
			t.Fatalf("err: %s", err)
		}
		if idx != 2 {
			t.Fatalf("bad index: %d", idx)
		}
		if !reflect.DeepEqual(res, areas) {
			t.Fatalf("bad: %#v", res)
		}

		// Check that the index was updated.
		if idx := s.maxIndex("areas"); idx != 2 {
			t.Fatalf("bad index: %d", idx)
		}
	}()
}
