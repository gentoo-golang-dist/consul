//go:build consulent
// +build consulent

package area

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	libserf "github.com/hashicorp/consul/lib/serf"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

type MockPool struct{}

func (p *MockPool) GetConnection(datacenter, addr string) (net.Conn, error) {
	return net.Dial("tcp", addr)
}

func (p *MockPool) GetConnectionForPing(datacenter, addr string) (net.Conn, error) {
	return net.Dial("tcp", addr)
}

type MockServer struct {
	network  *Network
	ln       net.Listener
	returnFn func()
}

func NewMockServer(network *Network) *MockServer {
	return &MockServer{
		network: network,
	}
}

func (s *MockServer) Start(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() {
		ln.Close()
	})

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}

			buf := make([]byte, 1)
			if read, err := conn.Read(buf); err != nil || read != 1 {
				conn.Close()
				return
			}

			if err := s.network.Dispatch(conn); err != nil {
				conn.Close()
				return
			}
		}
	}()

	s.ln = ln
}

func (s *MockServer) Addr() net.Addr {
	return s.ln.Addr()
}

func (s *MockServer) Port() int {
	return s.ln.Addr().(*net.TCPAddr).Port
}

func TestArea_Integration(t *testing.T) {
	pool := MockPool{}
	local := NewNetwork("dc1", &pool)

	ls := NewMockServer(local)
	ls.Start(t)

	config := libserf.DefaultConfig()
	config.NodeName = "local"
	config.MemberlistConfig.AdvertiseAddr = "127.0.0.1"
	config.MemberlistConfig.AdvertisePort = ls.Port()
	lc, err := local.AddArea(testutil.Logger(t), "to-dc2", "dc2", config)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	remote := NewNetwork("dc2", &pool)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	rs := NewMockServer(remote)
	rs.Start(t)

	config = libserf.DefaultConfig()
	config.NodeName = "remote"
	config.MemberlistConfig.AdvertiseAddr = "127.0.0.1"
	config.MemberlistConfig.AdvertisePort = rs.Port()
	rc, err := remote.AddArea(testutil.Logger(t), "to-dc1", "dc1", config)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Join the two areas.
	if _, err := lc.Join([]string{rs.Addr().String()}, true); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Wait for the join to finish.
	retry.Run(t, func(r *retry.R) {
		if got, want := len(lc.Members()), 2; got != want {
			r.Fatalf("got %d local members want %d", got, want)
		}
		if got, want := len(rc.Members()), 2; got != want {
			r.Fatalf("got %d remote members want %d", got, want)
		}
	})

	// Make sure the list and get methods work.
	for _, n := range []*Network{local, remote} {
		for _, areaID := range n.ListAreas() {
			cluster, ok := n.GetArea(areaID)
			if !ok {
				t.Fatalf("bad: %q", areaID)
			}
			if n := len(cluster.Members()); n != 2 {
				t.Fatalf("bad: %d", n)
			}
		}
	}

	// Remove all the areas.
	for _, n := range []*Network{local, remote} {
		for _, areaID := range n.ListAreas() {
			if err := n.RemoveArea(areaID); err != nil {
				t.Fatalf("err: %v", err)
			}
		}
	}
}
