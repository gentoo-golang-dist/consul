//go:build consulent
// +build consulent

package consul

import (
	"os"
	"testing"
	"time"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func TestGossipSyncer_syncGossip(t *testing.T) {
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

	// Inject a new area.
	req := structs.AreaRequest{
		Datacenter: "dc1",
		Op:         structs.AreaCreate,
		Area: &structs.Area{
			PeerDatacenter: "dc2",
		},
	}
	var areaID types.AreaID
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &areaID)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait to make sure the syncer adds it to the gossip network and the
	// router.
	retry.Run(t, func(r *retry.R) {
		if _, ok := s1.gossipNetwork.GetArea(areaID); !ok {
			r.Fatalf("no cluster")
		}

		maps, err := s1.router.GetDatacenterMaps()
		if err != nil {
			r.Fatal(err)
		}

		for _, entry := range maps {
			if entry.AreaID == areaID {
				return
			}
		}
		r.Fatal("area not in router")
	})

	// Fire up a second local server and make sure it flood joins.
	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Bootstrap = false
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()
	joinLAN(t, s2, s1)

	// Wait to see two members in the area.
	retry.Run(t, func(r *retry.R) {
		cluster, ok := s1.gossipNetwork.GetArea(areaID)
		if !ok {
			r.Fatal("no cluster")
		}
		if got, want := len(cluster.Members()), 2; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})

	// Delete the area.
	req.Op = structs.AreaDelete
	req.Area.ID = areaID
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &areaID)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait to make sure the syncer removes it from the gossip network and
	// the router.
	timer := &retry.Timer{Timeout: 10 * time.Second, Wait: 250 * time.Millisecond}
	retry.RunWith(timer, t, func(r *retry.R) {
		if _, ok := s1.gossipNetwork.GetArea(areaID); ok {
			r.Fatal("still has a cluster")
		}

		maps, err := s1.router.GetDatacenterMaps()
		if err != nil {
			r.Fatal(err)
		}
		for _, entry := range maps {
			if entry.AreaID == areaID {
				r.Fatal("area still in router")
			}
		}
	})

	// Make sure there's no snapshot left behind.
	path := s1.serfSnapshotPath(areaID)
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		t.Fatalf("bad: %v", err)
	}
}

func TestGossipSyncer_updateArea(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.TLSConfig.InternalRPC.VerifyOutgoing = true
		c.TLSConfig.InternalRPC.CAFile = "../../test/ca/root.cer"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()
	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Inject a new area.
	req := structs.AreaRequest{
		Datacenter: "dc1",
		Op:         structs.AreaCreate,
		Area: &structs.Area{
			PeerDatacenter: "dc2",
		},
	}
	var areaID types.AreaID
	err := msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &areaID)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait to make sure the syncer adds it to the gossip network and the
	// router.
	retry.Run(t, func(r *retry.R) {
		if _, ok := s1.gossipNetwork.GetArea(areaID); !ok {
			r.Fatalf("no cluster")
		}

		maps, err := s1.router.GetDatacenterMaps()
		if err != nil {
			r.Fatal(err)
		}

		for _, entry := range maps {
			if entry.AreaID == areaID {
				return
			}
		}
		r.Fatal("area not in router")
	})

	// Update the area's settings
	req.Op = structs.AreaUpdate
	req.Area.UseTLS = true
	req.Area.ID = areaID
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &areaID)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait to make sure the syncer updates the area in the gossip network
	retry.Run(t, func(r *retry.R) {
		if !s1.tlsConfigurator.UseTLS("dc2") {
			r.Fatal("tls not enabled for gossip network")
		}

		tlsEnabled, err := s1.router.TLSEnabled(areaID)
		if err != nil {
			r.Fatal(err)
		}
		if !tlsEnabled {
			r.Fatal("tls not enabled for router")
		}

		return
	})
}

func TestGossipSyncer_retryJoinArea(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec1 := rpcClient(t, s1)
	defer codec1.Close()
	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()
	codec2 := rpcClient(t, s2)
	defer codec2.Close()
	testrpc.WaitForLeader(t, s2.RPC, "dc2")

	// Set up the area in dc1.
	req := structs.AreaRequest{
		Datacenter: "dc1",
		Op:         structs.AreaCreate,
		Area: &structs.Area{
			PeerDatacenter: "dc2",
		},
	}
	var areaID types.AreaID
	err := msgpackrpc.CallWithCodec(codec1, "Operator.AreaApply", &req, &areaID)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Set up the reciprocal area in dc2 with a retry join.
	req.Datacenter = "dc2"
	req.Area.PeerDatacenter = "dc1"
	req.Area.RetryJoin = []string{s1.config.RPCAddr.String()}
	var reply string
	err = msgpackrpc.CallWithCodec(codec2, "Operator.AreaApply", &req, &reply)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait to see two members in the area.
	retry.Run(t, func(r *retry.R) {
		cluster, ok := s1.gossipNetwork.GetArea(areaID)
		if !ok {
			r.Fatal("no cluster")
		}
		if got, want := len(cluster.Members()), 2; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})

	// Run an RPC in both directions to make sure things are working.
	for _, dc := range []string{"dc1", "dc2"} {
		for _, codec := range []rpc.ClientCodec{codec1, codec2} {
			kvreq := structs.KVSRequest{
				Datacenter: dc,
				Op:         api.KVSet,
				DirEnt: structs.DirEntry{
					Key:   "hello",
					Value: []byte(dc),
				},
			}

			var kvreply bool
			err := msgpackrpc.CallWithCodec(codec, "KVS.Apply",
				&kvreq, &kvreply)
			if err != nil {
				t.Fatalf("err: %v", err)
			}
		}
	}
}
