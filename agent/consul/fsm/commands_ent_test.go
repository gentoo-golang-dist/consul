//go:build consulent
// +build consulent

package fsm

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestFSM_Area_CRUD(t *testing.T) {
	logger := testutil.Logger(t)
	fsm, err := New(nil, logger)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	req := structs.AreaRequest{
		Datacenter: "dc1",
		Op:         structs.AreaCreate,
		Area: &structs.Area{
			ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
			PeerDatacenter: "dc2",
		},
	}
	buf, err := structs.Encode(structs.AreaRequestType, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	resp := fsm.Apply(makeLog(buf))
	if resp != nil {
		t.Fatalf("resp: %v", resp)
	}

	_, area, err := fsm.state.AreaGet(nil, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if area == nil {
		t.Fatalf("bad")
	}

	req.Op = structs.AreaUpdate
	req.Area.UseTLS = true
	buf, err = structs.Encode(structs.AreaRequestType, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	resp = fsm.Apply(makeLog(buf))
	if resp != nil {
		t.Fatalf("resp: %v", resp)
	}

	_, area, err = fsm.state.AreaGet(nil, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if area == nil || !area.UseTLS {
		t.Fatalf("bad: %v", area)
	}

	req.Op = structs.AreaDelete
	req.Area.ID = "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb"
	buf, err = structs.Encode(structs.AreaRequestType, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	resp = fsm.Apply(makeLog(buf))
	if resp != nil {
		t.Fatalf("resp: %v", resp)
	}

	_, area, err = fsm.state.AreaGet(nil, "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if area != nil {
		t.Fatalf("bad")
	}
}
