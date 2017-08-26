package consul

import (
	"os"
	"testing"

	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/hashicorp/serf/serf"
)

func TestOperator_SegmentList(t *testing.T) {
	dir1, s1 := testServerWithConfig(t, func(conf *Config) {
		segment := NetworkSegment{
			Name:      "alpha",
			Bind:      "127.0.0.1",
			Advertise: "127.0.0.1",
		}
		segment.SerfConfig = serf.DefaultConfig()
		segment.SerfConfig.MemberlistConfig.BindAddr = "127.0.0.1"
		segment.SerfConfig.MemberlistConfig.BindPort = 0
		segment.SerfConfig.MemberlistConfig.SuspicionMult = 2
		segment.SerfConfig.MemberlistConfig.ProbeTimeout = 50 * time.Millisecond
		segment.SerfConfig.MemberlistConfig.ProbeInterval = 100 * time.Millisecond
		segment.SerfConfig.MemberlistConfig.GossipInterval = 100 * time.Millisecond

		conf.Segments = []NetworkSegment{segment}
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}

	var reply []string
	err := msgpackrpc.CallWithCodec(codec, "Operator.SegmentList", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply) != 1 {
		t.Fatalf("bad: %v", reply)
	}
	if reply[0] != "alpha" {
		t.Fatalf("bad: %v", reply)
	}
}

func TestOperator_SegmentList_ACLDeny(t *testing.T) {
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLDatacenter = "dc1"
		c.ACLMasterToken = "root"
		c.ACLDefaultPolicy = "deny"

		segment := NetworkSegment{
			Name:      "alpha",
			Bind:      "127.0.0.1",
			Advertise: "127.0.0.1",
		}
		segment.SerfConfig = serf.DefaultConfig()
		segment.SerfConfig.MemberlistConfig.BindAddr = "127.0.0.1"
		segment.SerfConfig.MemberlistConfig.BindPort = 0
		segment.SerfConfig.MemberlistConfig.SuspicionMult = 2
		segment.SerfConfig.MemberlistConfig.ProbeTimeout = 50 * time.Millisecond
		segment.SerfConfig.MemberlistConfig.ProbeInterval = 100 * time.Millisecond
		segment.SerfConfig.MemberlistConfig.GossipInterval = 100 * time.Millisecond

		c.Segments = []NetworkSegment{segment}
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	req := structs.DCSpecificRequest{
		Datacenter: "dc1",
	}

	var reply []string
	err := msgpackrpc.CallWithCodec(codec, "Operator.SegmentList", &req, &reply)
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
				Type:  structs.ACLTypeClient,
				Rules: rules,
			},
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		if err := msgpackrpc.CallWithCodec(codec, "ACL.Apply", &req, &token); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	req.Token = token
	err = msgpackrpc.CallWithCodec(codec, "Operator.SegmentList", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(reply) != 1 {
		t.Fatalf("bad: %v", reply)
	}
	if reply[0] != "alpha" {
		t.Fatalf("bad: %v", reply)
	}
}
