// +build consulent

package consul

import (
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/ipaddr"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func TestGossipEndpoint_GossipDialer(t *testing.T) {
	maybeSkipEntTest(t)

	ports := freeport.MustTake(1)
	defer freeport.Return(ports)

	listenAddr := ipaddr.FormatAddressPort("127.0.0.1", ports[0])

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer ln.Close()

	errCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()

		buf := make([]byte, 16)
		n, err := conn.Read(buf)
		if err != nil {
			errCh <- err
			return
		}

		// Make sure this sent the mode byte when it did the dial.
		if n != 1 || buf[0] != byte(pool.RPCGossip) {
			errCh <- fmt.Errorf("bad: %#v", buf)
		}
		errCh <- nil
	}()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dialer := &GossipDialer{pool: s1.connPool, tlsFunc: func(string) bool { return false }}
	conn, err := dialer.DialTimeout("dc1", "mynode", ln.Addr().String(), 1*time.Second)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer conn.Close()

	if err := <-errCh; err != nil {
		t.Fatalf("server err: %v", err)
	}
}

func testAreaPair(s1, s2 *Server, t *testing.T) {
	useTLS := s1.config.UseTLS && s2.config.UseTLS

	// Set up an area for dc1
	var s1Area types.AreaID
	{
		req := structs.AreaRequest{
			Datacenter: "dc1",
			Area: &structs.Area{
				PeerDatacenter: "dc2",
				UseTLS:         useTLS,
			},
			Op: structs.AreaCreate,
		}

		err := s1.RPC("Operator.AreaApply", &req, &s1Area)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Set up an area for dc2
	var s2Area types.AreaID
	{
		req := structs.AreaRequest{
			Datacenter: "dc2",
			Area: &structs.Area{
				PeerDatacenter: "dc1",
				UseTLS:         useTLS,
			},
			Op: structs.AreaCreate,
		}

		err := s2.RPC("Operator.AreaApply", &req, &s2Area)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Join s1 to dc2
	retry.Run(t, func(r *retry.R) {
		req := structs.AreaSpecificRequest{
			ID:         s1Area,
			Datacenter: "dc1",
			Join:       []string{s2.config.RPCAddr.String()},
		}

		var reply structs.AreaJoinResponse
		err := s1.RPC("Operator.AreaJoin", &req, &reply)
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

	// Join s2 to dc1
	retry.Run(t, func(r *retry.R) {
		req := structs.AreaSpecificRequest{
			ID:         s2Area,
			Datacenter: "dc2",
			Join:       []string{s1.config.RPCAddr.String()},
		}

		var reply structs.AreaJoinResponse
		err := s2.RPC("Operator.AreaJoin", &req, &reply)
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

	// Make sure both areas have both members
	{
		req := structs.AreaSpecificRequest{
			Datacenter: "dc1",
			ID:         s1Area,
		}
		var reply structs.AreaMembersResponse
		err := s1.RPC("Operator.AreaMembers", &req, &reply)
		if err != nil {
			t.Fatal(err)
		}
		if reply.Area == nil {
			t.Fatal("nil area")
		}
		if got, want := len(reply.Members), 2; got != want {
			t.Fatalf("got %d want %d", got, want)
		}
	}

	{
		req := structs.AreaSpecificRequest{
			Datacenter: "dc2",
			ID:         s2Area,
		}
		var reply structs.AreaMembersResponse
		err := s2.RPC("Operator.AreaMembers", &req, &reply)
		if err != nil {
			t.Fatal(err)
		}
		if reply.Area == nil {
			t.Fatal("nil area")
		}
		if got, want := len(reply.Members), 2; got != want {
			t.Fatalf("got %d want %d", got, want)
		}
	}
}

func TestGossipEndpoint_TLSToTLS(t *testing.T) {
	maybeSkipEntTest(t)
	// Set up a server with TLS configured
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.CAFile = "../../test/client_certs/rootca.crt"
		c.CertFile = "../../test/client_certs/server.crt"
		c.KeyFile = "../../test/client_certs/server.key"
		c.VerifyOutgoing = true
		c.VerifyIncoming = true
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	// Add a second server with TLS configured
	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.CAFile = "../../test/client_certs/rootca.crt"
		c.CertFile = "../../test/client_certs/server.crt"
		c.KeyFile = "../../test/client_certs/server.key"
		c.VerifyOutgoing = true
		c.VerifyIncoming = true
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s2.RPC, "dc2")

	testAreaPair(s1, s2, t)
}

func TestGossipEndpoint_TLSToNoTLS(t *testing.T) {
	maybeSkipEntTest(t)
	// Set up a server with no TLS configured
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	// Add a second server with TLS configured
	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.CAFile = "../../test/client_certs/rootca.crt"
		c.CertFile = "../../test/client_certs/server.crt"
		c.KeyFile = "../../test/client_certs/server.key"
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s2.RPC, "dc2")

	testAreaPair(s1, s2, t)
}

func TestGossipEndpoint_TLSToFullVerify(t *testing.T) {
	maybeSkipEntTest(t)
	// Set up a server with TLS and VerifyIncoming set
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.CAFile = "../../test/client_certs/rootca.crt"
		c.CertFile = "../../test/client_certs/server.crt"
		c.KeyFile = "../../test/client_certs/server.key"
		c.VerifyIncoming = true
		c.VerifyOutgoing = true
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	// Add a second server with TLS configured but no verify
	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.CAFile = "../../test/client_certs/rootca.crt"
		c.CertFile = "../../test/client_certs/server.crt"
		c.KeyFile = "../../test/client_certs/server.key"
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s2.RPC, "dc2")

	testAreaPair(s1, s2, t)
}
