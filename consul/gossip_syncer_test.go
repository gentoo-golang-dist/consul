package consul

import (
	"fmt"
	"net/rpc"
	"os"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/consul/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/net-rpc-msgpackrpc"
)

func TestGossipSyncer_syncGossip(t *testing.T) {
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
	if err := testrpc.WaitForResult(func() (bool, error) {
		if _, ok := s1.gossipNetwork.GetArea(areaID); !ok {
			return false, fmt.Errorf("no cluster")
		}

		maps, err := s1.router.GetDatacenterMaps()
		if err != nil {
			return false, err
		}
		for _, entry := range maps {
			if entry.AreaID == areaID {
				return true, nil
			}
		}
		return false, fmt.Errorf("area not in router")
	}); err != nil {
		t.Fatal(err)
	}

	// Fire up a second local server and make sure it flood joins.
	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Bootstrap = false
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()
	addr := fmt.Sprintf("127.0.0.1:%d",
		s1.config.SerfLANConfig.MemberlistConfig.BindPort)
	if _, err := s2.JoinLAN([]string{addr}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait to see two members in the area.
	if err := testrpc.WaitForResult(func() (bool, error) {
		cluster, ok := s1.gossipNetwork.GetArea(areaID)
		if !ok {
			return false, fmt.Errorf("no cluster")
		}
		if n := len(cluster.Members()); n != 2 {
			return false, fmt.Errorf("too few members %d", n)
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Delete the area.
	req.Op = structs.AreaDelete
	req.Area.ID = areaID
	err = msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &areaID)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait to make sure the syncer removes it from the gossip network and
	// the router.
	if err := testrpc.WaitForResult(func() (bool, error) {
		if _, ok := s1.gossipNetwork.GetArea(areaID); ok {
			return false, fmt.Errorf("still has a cluster")
		}

		maps, err := s1.router.GetDatacenterMaps()
		if err != nil {
			return false, err
		}
		for _, entry := range maps {
			if entry.AreaID == areaID {
				return false, fmt.Errorf("area still in router")
			}
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Make sure there's no snapshot left behind.
	path := s1.serfSnapshotPath(areaID)
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		t.Fatalf("bad: %v", err)
	}
}

func TestGossipSyncer_retryJoinArea(t *testing.T) {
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
	if err := testrpc.WaitForResult(func() (bool, error) {
		cluster, ok := s1.gossipNetwork.GetArea(areaID)
		if !ok {
			return false, fmt.Errorf("no cluster")
		}
		if n := len(cluster.Members()); n != 2 {
			return false, fmt.Errorf("too few members %d", n)
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}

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
