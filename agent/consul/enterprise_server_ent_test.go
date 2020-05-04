// +build consulent

package consul

import (
	"net"
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/router"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/hashicorp/serf/coordinate"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"
)

type MockCluster struct {
	members []serf.Member
}

func (c *MockCluster) NumNodes() int {
	return len(c.members)
}

func (c *MockCluster) Members() []serf.Member {
	return c.members
}

func (c *MockCluster) GetCoordinate() (*coordinate.Coordinate, error) {
	return nil, nil
}

func (c *MockCluster) GetCachedCoordinate(name string) (*coordinate.Coordinate, bool) {
	return nil, true
}

type MockPinger struct{}

func (_ *MockPinger) Ping(_ string, _ string, _ net.Addr, _ int) (bool, error) {
	return true, nil
}

func TestEntServer_canMultiplex(t *testing.T) {
	s := Server{config: &Config{Datacenter: "dc1"}}
	s.router = router.NewRouter(nil, "dc1", "s1")
	cluster := &MockCluster{members: []serf.Member{
		{Tags: map[string]string{"role": "consul", "dc": "dc2", "build": "1.7.2", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.1")},
		{Tags: map[string]string{"role": "consul", "dc": "dc3", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.2")},
		{Tags: map[string]string{"role": "consul", "dc": "dc2", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.2")},
		{Tags: map[string]string{"role": "consul", "dc": "dc1", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.2")},
		{Tags: map[string]string{"role": "consul", "dc": "dc1", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.3")},
	}}
	s.router.AddArea("area-id", cluster, &MockPinger{})

	require.False(t, s.canMultiplex("dc1", "127.0.0.1:1"))
	require.False(t, s.canMultiplex("dc2", "127.0.0.1:1"))
	require.False(t, s.canMultiplex("dc2", "127.0.0.1:8300"))
	require.True(t, s.canMultiplex("dc2", "127.0.0.2:8300"))
	require.True(t, s.canMultiplex("dc2", "127.0.0.2:8300"))
	require.True(t, s.canMultiplex("dc1", "127.0.0.3:8300"))
}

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
