// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/hashicorp/serf/serf"
)

func TestAgent_HandleEnterpriseLeave(t *testing.T) {
	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dir2, s2 := testServerDCBootstrap(t, "dc1", false)
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerDCBootstrap(t, "dc1", false)
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	joinLAN(t, s2, s1)
	joinLAN(t, s3, s1)
	retry.Run(t, func(r *retry.R) {
		r.Check(wantPeers(s1, 3))
		r.Check(wantPeers(s2, 3))
		r.Check(wantPeers(s3, 3))
	})

	req := structs.AreaRequest{
		Datacenter: "dc1",
		Op:         structs.AreaCreate,
		Area: &structs.Area{
			PeerDatacenter: "dc2",
		},
	}

	codec := rpcClient(t, s1)
	defer codec.Close()
	var id types.AreaID
	if err := msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &id); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		cluster, ok := s1.gossipNetwork.GetArea(id)
		if !ok {
			r.Fatal("no cluster")
		}
		if cluster.NumNodes() != 3 {
			r.Fatal("not 3 members")
		}
	})

	if err := s2.Leave(); err != nil {
		t.Fatal("leave failed: ", err)
	}

	retry.Run(t, func(r *retry.R) {
		cluster, ok := s1.gossipNetwork.GetArea(id)
		if !ok {
			r.Fatal("no cluster")
		}
		for _, m := range cluster.Members() {
			if m.Name == s2.config.NodeName+".dc1" && m.Status != serf.StatusLeft {
				r.Fatal("status should be left")
			}
		}
	})
}
