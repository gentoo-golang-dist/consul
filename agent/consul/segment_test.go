// +build ent

package consul

import (
	"encoding/base64"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/testutil/retry"
	"github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/hashicorp/serf/serf"
)

func TestSegment_KeyringOperation(t *testing.T) {
	t.Parallel()

	key1 := "H1dfkSZOVnP/JUnaBfTzXg=="
	keyBytes1, err := base64.StdEncoding.DecodeString(key1)
	if err != nil {
		t.Fatalf("err: %s", err)
	}
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.SerfLANConfig.MemberlistConfig.SecretKey = keyBytes1
		c.SerfWANConfig.MemberlistConfig.SecretKey = keyBytes1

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

	var out structs.KeyringResponses
	req := structs.KeyringRequest{
		Operation:  structs.KeyringList,
		Datacenter: "dc1",
	}
	if err := msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &req, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Three responses (local lan/wan pools, plus segment) from single-node cluster
	if len(out.Responses) != 3 {
		t.Fatalf("bad: %#v", out)
	}
	if _, ok := out.Responses[0].Keys[key1]; !ok {
		t.Fatalf("bad: %#v", out)
	}
	wanResp, lanResp := 0, 0
	for _, resp := range out.Responses {
		if resp.WAN {
			wanResp++
		} else {
			lanResp++
		}
	}
	if lanResp != 2 || wanResp != 1 {
		t.Fatalf("should have two lan responses and one wan response")
	}
}

func TestSegment_JoinSegment_Flood(t *testing.T) {
	t.Parallel()

	// Set up two servers with segments.
	configFn := func(conf *Config) {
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
	}
	dir1, s1 := testServerWithConfig(t, configFn)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dir2, s2 := testServerWithConfig(t, func(conf *Config) {
		configFn(conf)
		conf.Bootstrap = false
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Do just a LAN join for the new server and make sure it
	// gets flood joined to the alpha segment.
	joinLAN(t, s2, s1)
	waitForLeader(s1, s2)

	for _, s := range []*Server{s1, s2} {
		retry.Run(t, func(r *retry.R) {
			segment := s.LANSegments()["alpha"]
			if got, want := len(segment.Members()), 2; got != want {
				r.Fatalf("got %d LAN members for %s want %d", got, s.config.NodeName, want)
			}
		})
	}
}

func TestSegment_Reconcile(t *testing.T) {
	t.Parallel()

	configFn := func(conf *Config) {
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

		conf.Bootstrap = false
		conf.BootstrapExpect = 3
		conf.Segments = []NetworkSegment{segment}
	}

	dir1, s1 := testServerWithConfig(t, configFn)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dir2, s2 := testServerWithConfig(t, configFn)
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerWithConfig(t, configFn)
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	// Join a client before we join the servers, which will force a
	// reconcile once the leader steps up.
	dir4, c1 := testClientWithConfig(t, func(conf *Config) {
		conf.Segment = "alpha"
	})
	defer os.RemoveAll(dir4)
	defer c1.Shutdown()
	if _, err := c1.JoinLAN([]string{s1.LANSegmentAddr("alpha")}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Now join the servers so we get an election.
	joinLAN(t, s1, s2)
	joinLAN(t, s1, s3)
	waitForLeader(s1, s2)

	// Make sure the client gets registered.
	retry.Run(t, func(r *retry.R) {
		_, node, err := s1.fsm.State().GetNode(c1.config.NodeName)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if node == nil {
			r.Fatal("client not registered")
		}
	})

	// Make the client leave then make sure it gets pulled out of the catalog.
	if err := c1.Leave(); err != nil {
		t.Fatalf("err: %v", err)
	}
	retry.Run(t, func(r *retry.R) {
		_, node, err := s1.fsm.State().GetNode(c1.config.NodeName)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if node != nil {
			r.Fatal("client still registered")
		}
	})

	// Now join it with the same name in another segment.
	dir5, c2 := testClientWithConfig(t, func(conf *Config) {
		conf.NodeName = c1.config.NodeName
		conf.Segment = ""
	})
	defer os.RemoveAll(dir5)
	defer c2.Shutdown()
	if _, err := c2.JoinLAN([]string{s1.LANSegmentAddr("")}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// There's no way to kick a reconcile and wait for it, so we have to
	// call it manually on the leader.
	var kicked bool
	for _, s := range []*Server{s1, s2, s3} {
		if s.IsLeader() {
			if err := s.reconcile(); err != nil {
				t.Fatalf("err: %v", err)
			}
			kicked = true
		}
	}
	if !kicked {
		t.Fatalf("can't reconcile again")
	}

	// Make sure the client gets registered again.
	retry.Run(t, func(r *retry.R) {
		_, node, err := s1.fsm.State().GetNode(c1.config.NodeName)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if node == nil {
			r.Fatal("client not registered")
		}
	})
}
