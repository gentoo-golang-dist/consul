// +build consulent

package consul

import (
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	libserf "github.com/hashicorp/consul/lib/serf"
	"github.com/hashicorp/consul/testrpc"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"
)

func TestOperator_SegmentList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(conf *Config) {
		segment := NetworkSegment{
			Name:      "alpha",
			Bind:      "127.0.0.1",
			Advertise: "127.0.0.1",
		}
		segment.SerfConfig = libserf.DefaultConfig()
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
	require.Equal(t, []string{"", "alpha"}, reply)
}

func TestOperator_SegmentAddr(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(conf *Config) {
		segment := NetworkSegment{
			Name:      "alpha",
			Port:      101,
			Bind:      "127.0.0.1",
			Advertise: "127.0.0.2",
		}
		segment.SerfConfig = libserf.DefaultConfig()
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

	req := structs.SegmentAddrRequest{
		Datacenter: "dc1",
		Segment:    "alpha",
	}

	var reply string
	err := msgpackrpc.CallWithCodec(codec, "Operator.SegmentAddr", &req, &reply)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.2:101", reply)
}

func TestOperator_SegmentList_ACLDeny(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"

		segment := NetworkSegment{
			Name:      "alpha",
			Bind:      "127.0.0.1",
			Advertise: "127.0.0.1",
		}
		segment.SerfConfig = libserf.DefaultConfig()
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
	err = msgpackrpc.CallWithCodec(codec, "Operator.SegmentList", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	require.Equal(t, []string{"", "alpha"}, reply)
}
