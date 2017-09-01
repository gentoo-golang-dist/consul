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
	configFunc := func(conf *Config) {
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
	dir1, s1 := testServerWithConfig(t, configFunc)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dir2, s2 := testServerWithConfig(t, func(conf *Config) {
		configFunc(conf)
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
