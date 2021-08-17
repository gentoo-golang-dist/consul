// +build consulent

package consul

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
)

func TestOperator_AreaApply(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.AreaRequest{
		Datacenter: "dc1",
		Area: &structs.Area{
			RetryJoin: []string{"127.0.0.1", "127.0.0.2"},
		},
	}

	var reply types.AreaID
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err == nil || !strings.Contains(err.Error(), "unknown area operation") {
		t.Fatalf("err: %v", err)
	}

	req.Op = structs.AreaCreate
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err == nil || !strings.Contains(err.Error(), "peer datacenter must be set") {
		t.Fatalf("err: %v", err)
	}

	req.Area.PeerDatacenter = "dc1"
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err == nil || !strings.Contains(err.Error(), "peer datacenter must not be") {
		t.Fatalf("err: %v", err)
	}

	req.Area.ID = "nope"
	req.Area.PeerDatacenter = "dc2"
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err == nil || !strings.Contains(err.Error(), "ID must be empty") {
		t.Fatalf("err: %v", err)
	}

	req.Area.ID = ""
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	_, area, err := s1.fsm.State().AreaGet(nil, reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	req.Area.ID = reply
	req.Area.CreateIndex = area.CreateIndex
	req.Area.ModifyIndex = area.ModifyIndex
	if !reflect.DeepEqual(area, req.Area) {
		t.Fatalf("bad: %#v", area)
	}

	req.Op = structs.AreaUpdate
	req.Area.UseTLS = true
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	_, area, err = s1.fsm.State().AreaGet(nil, reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	req.Area.ID = reply
	req.Area.CreateIndex = area.CreateIndex
	req.Area.ModifyIndex = area.ModifyIndex
	if !reflect.DeepEqual(area, req.Area) {
		t.Fatalf("bad: %#v", area)
	}

	req.Op = structs.AreaDelete
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	_, area, err = s1.fsm.State().AreaGet(nil, reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if area != nil {
		t.Fatalf("bad")
	}
}

func TestOperator_AreaApply_ACLDeny(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.AreaRequest{
		Datacenter: "dc1",
		Op:         structs.AreaCreate,
		Area: &structs.Area{
			PeerDatacenter: "dc2",
		},
	}

	var reply types.AreaID
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	req.Op = structs.AreaDelete
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	var token string
	{
		var rules = `
                    operator = "write"
                `

		req := structs.ACLRequest{
			Datacenter: "dc1",
			Op:         structs.ACLSet,
			ACL: structs.ACL{
				Name:  "User token",
				Type:  structs.ACLTokenTypeClient,
				Rules: rules,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &req, &token); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	req.Token = token
	req.Op = structs.AreaCreate
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	req.Op = structs.AreaDelete
	req.Area.ID = reply
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestOperator_AreaList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}

	var reply structs.IndexedAreas
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaList", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply.Areas) != 0 {
		t.Fatalf("bad: %#v", reply)
	}

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaList", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply.Areas) != 1 {
		t.Fatalf("bad: %#v", reply)
	}
	area.CreateIndex = 23
	area.ModifyIndex = 23
	if reply.Index != 23 || !reflect.DeepEqual(area, reply.Areas[0]) {
		t.Fatalf("bad: %#v", reply)
	}
}

func TestOperator_AreaList_ACLDeny(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	req := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}

	var reply structs.IndexedAreas
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaList", &req, &reply)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	var token string
	{
		var rules = `
                    operator = "read"
                `

		req := structs.ACLRequest{
			Datacenter: "dc1",
			Op:         structs.ACLSet,
			ACL: structs.ACL{
				Name:  "User token",
				Type:  structs.ACLTokenTypeClient,
				Rules: rules,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &req, &token); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	req.Token = token
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaList", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply.Areas) != 1 {
		t.Fatalf("bad: %#v", reply)
	}
	area.CreateIndex = 23
	area.ModifyIndex = 23
	if reply.Index != 23 || !reflect.DeepEqual(area, reply.Areas[0]) {
		t.Fatalf("bad: %#v", reply)
	}
}

func TestOperator_AreaGet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.AreaSpecificRequest{
		Datacenter: "dc1",
		ID:         "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
	}

	var reply structs.IndexedAreas
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaGet", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply.Areas) != 0 {
		t.Fatalf("bad: %#v", reply)
	}

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaGet", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply.Areas) != 1 {
		t.Fatalf("bad: %#v", reply)
	}
	area.CreateIndex = 23
	area.ModifyIndex = 23
	if reply.Index != 23 || !reflect.DeepEqual(area, reply.Areas[0]) {
		t.Fatalf("bad: %#v", reply)
	}
}

func TestOperator_AreaGet_ACLDeny(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	req := structs.AreaSpecificRequest{
		Datacenter: "dc1",
		ID:         "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
	}

	var reply structs.IndexedAreas
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaGet", &req, &reply)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	var token string
	{
		var rules = `
                    operator = "read"
                `

		req := structs.ACLRequest{
			Datacenter: "dc1",
			Op:         structs.ACLSet,
			ACL: structs.ACL{
				Name:  "User token",
				Type:  structs.ACLTokenTypeClient,
				Rules: rules,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &req, &token); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	req.Token = token
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaGet", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply.Areas) != 1 {
		t.Fatalf("bad: %#v", reply)
	}
	area.CreateIndex = 23
	area.ModifyIndex = 23
	if reply.Index != 23 || !reflect.DeepEqual(area, reply.Areas[0]) {
		t.Fatalf("bad: %#v", reply)
	}
}

func TestOperator_AreaMembers(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.AreaSpecificRequest{
		Datacenter: "dc1",
		ID:         "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
	}

	var reply structs.AreaMembersResponse
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaMembers", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if reply.Area != nil {
		t.Fatalf("bad")
	}

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	// We need to wait for the gossip network to get setup.
	retry.Run(t, func(r *retry.R) {
		err := msgpackrpc.CallWithCodec(codec, "Operator.AreaMembers", &req, &reply)
		if err != nil {
			r.Fatal(err)
		}
		if reply.Area == nil {
			r.Fatal("nil area")
		}
		if got, want := len(reply.Members), 1; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})
}

func TestOperator_AreaMembers_ACLDeny(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	req := structs.AreaSpecificRequest{
		Datacenter: "dc1",
		ID:         "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
	}

	var reply structs.AreaMembersResponse
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaMembers", &req, &reply)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	var token string
	{
		var rules = `
                    operator = "read"
                `

		req := structs.ACLRequest{
			Datacenter: "dc1",
			Op:         structs.ACLSet,
			ACL: structs.ACL{
				Name:  "User token",
				Type:  structs.ACLTokenTypeClient,
				Rules: rules,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &req, &token); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// We need to wait for the gossip network to get setup.
	req.Token = token
	retry.Run(t, func(r *retry.R) {
		err := msgpackrpc.CallWithCodec(codec, "Operator.AreaMembers", &req, &reply)
		if err != nil {
			r.Fatal(err)
		}
		if reply.Area == nil {
			r.Fatal("nil area")
		}
		if got, want := len(reply.Members), 1; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})
}

func TestOperator_AreaJoin(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.AreaSpecificRequest{
		Datacenter: "dc1",
		ID:         "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
	}

	var reply structs.AreaJoinResponse
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaJoin", &req, &reply)
	if err == nil || !strings.Contains(err.Error(), "no addresses given to join") {
		t.Fatalf("err: %v", err)
	}

	req.Join = []string{"127.0.0.3"}
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaJoin", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if reply.Area != nil {
		t.Fatalf("bad")
	}

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	// We need to wait for the gossip network to get setup.
	retry.Run(t, func(r *retry.R) {
		err := msgpackrpc.CallWithCodec(codec, "Operator.AreaJoin", &req, &reply)
		if err != nil {
			r.Fatal(err)
		}
		if reply.Area == nil {
			r.Fatal("nil area")
		}
		if got, want := len(reply.Results), 1; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})
}

func TestOperator_AreaJoin_ACLDeny(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	area := &structs.Area{
		ID:             "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		PeerDatacenter: "dc2",
		RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
	}
	if err := s1.fsm.State().AreaSet(23, area); err != nil {
		t.Fatalf("err: %v", err)
	}

	req := structs.AreaSpecificRequest{
		Datacenter: "dc1",
		ID:         "49970e5c-2c23-1a17-4fd0-fe9a0adf4bdb",
		Join:       []string{"127.0.0.3"},
	}

	var reply structs.AreaJoinResponse
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaJoin", &req, &reply)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	var token string
	{
		var rules = `
                    operator = "write"
                `

		req := structs.ACLRequest{
			Datacenter: "dc1",
			Op:         structs.ACLSet,
			ACL: structs.ACL{
				Name:  "User token",
				Type:  structs.ACLTokenTypeClient,
				Rules: rules,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &req, &token); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	// We need to wait for the gossip network to get setup.
	req.Token = token
	retry.Run(t, func(r *retry.R) {
		err := msgpackrpc.CallWithCodec(codec, "Operator.AreaJoin", &req, &reply)
		if err != nil {
			r.Fatal(err)
		}
		if reply.Area == nil {
			r.Fatal("nil area")
		}
		if got, want := len(reply.Results), 1; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})
}
