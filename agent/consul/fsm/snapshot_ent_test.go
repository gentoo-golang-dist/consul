// +build consulent

package fsm

import (
	"bytes"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
)

func TestFSM_SnapshotRestore_Ent(t *testing.T) {
	t.Parallel()
	req := require.New(t)
	logger := testutil.Logger(t)
	fsm, err := New(nil, logger)
	req.NoError(err)

	// Add some state
	area := structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
	}
	req.NoError(fsm.state.AreaSet(15, &area))

	lic := structs.StoredLicense{
		Valid:  true,
		Signed: "this is not the license you are looking for",
	}

	req.NoError(fsm.state.LicenseSet(20, &lic))

	req.NoError(fsm.state.NamespaceWrite(25, &pbnamespace.Namespace{
		Name: "foo",
	}, true))

	// Snapshot
	snap, err := fsm.Snapshot()
	req.NoError(err)
	defer snap.Release()

	// Persist
	buf := bytes.NewBuffer(nil)
	sink := &MockSink{buf, false}
	req.NoError(snap.Persist(sink))

	// Try to restore on a new FSM
	fsm2, err := New(nil, logger)
	req.NoError(err)

	// Do a restore
	req.NoError(fsm2.Restore(sink))

	// Verify areas are restored.
	_, areas, err := fsm2.state.AreaList(nil)
	req.NoError(err)
	req.Len(areas, 1)
	req.Equal(areas[0], &area)

	// Verify license is restored
	_, licRestored, err := fsm2.state.License(nil)
	req.NoError(err)
	req.NotNil(licRestored)
	req.True(licRestored.Valid)
	req.Equal(lic.Signed, licRestored.Signed)

	// Verify namespace is restored
	_, nsRestored, err := fsm2.state.NamespaceRead(nil, "foo")
	req.NoError(err)
	req.NotNil(nsRestored)
	req.Equal("foo", nsRestored.Name)

	idx, _, _ := fsm2.state.NamespaceRead(nil, "doesnt-exist")
	req.Equal(uint64(25), idx)

	// Snapshot
	snap, err = fsm2.Snapshot()
	req.NoError(err)
	defer snap.Release()

	// Persist
	buf = bytes.NewBuffer(nil)
	sink = &MockSink{buf, false}
	req.NoError(snap.Persist(sink))

	// Try to restore on the old FSM and make sure it abandons the old state
	// store.
	abandonCh := fsm.state.AbandonCh()
	req.NoError(fsm.Restore(sink))
	select {
	case <-abandonCh:
	default:
		req.Fail("Did not abandon")
	}
}
