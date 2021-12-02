//go:build consulent
// +build consulent

package area

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/tlsutil"
)

const (
	MAGIC = byte(9)
)

func TestDial_NoTLS(t *testing.T) {
	ports := freeport.MustTake(1)
	defer freeport.Return(ports)

	dc := "dc1"
	t1, err := tlsutil.NewConfigurator(tlsutil.Config{}, nil)
	require.NoError(t, err)

	src := &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ports[0]))
	require.NoError(t, err)
	defer l.Close()

	go func() {
		conn, err := dial(src, dc, l.Addr().String(), t1)
		require.NoError(t, err)
		defer conn.Close()
		_, err = conn.Write([]byte{MAGIC})
		require.NoError(t, err)
	}()
	conn, err := l.Accept()
	require.NoError(t, err)
	defer conn.Close()

	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{MAGIC}, buf)
}

func TestDial_WithTLS(t *testing.T) {
	ports := freeport.MustTake(1)
	defer freeport.Return(ports)

	dc := "dc1"
	t1, err := tlsutil.NewConfigurator(tlsutil.Config{AutoTLS: true}, nil)
	require.NoError(t, err)
	t1.UpdateAreaPeerDatacenterUseTLS(dc, true)

	src := &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ports[0]))
	require.NoError(t, err)
	defer l.Close()

	go func() {
		conn, err := dial(src, dc, l.Addr().String(), t1)
		require.NoError(t, err)
		defer conn.Close()
	}()
	conn, err := l.Accept()
	require.NoError(t, err)
	defer conn.Close()

	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{byte(pool.RPCTLS)}, buf)

	_, err = conn.Read(buf)
	require.Error(t, err)
}

func TestPoolChoser_GetConnection_NoMultiplex(t *testing.T) {
	dc := "dc1"
	ports := freeport.MustTake(1)
	defer freeport.Return(ports)

	src := &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}

	tlsConfigurator, err := tlsutil.NewConfigurator(tlsutil.Config{}, nil)
	require.NoError(t, err)

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ports[0]))
	require.NoError(t, err)
	defer l.Close()

	go func() {
		canMultiplex := func(_, _ string) bool {
			return false
		}
		p := NewPoolChoser(dc, src, tlsConfigurator, nil, canMultiplex)
		conn, err := p.GetConnection(dc, l.Addr().String())
		require.NoError(t, err)
		_, err = conn.Write([]byte{MAGIC})
		require.NoError(t, err)
		conn.Close()
	}()
	conn, err := l.Accept()
	require.NoError(t, err)
	defer conn.Close()

	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{MAGIC}, buf)
	_, err = conn.Read(buf)
	require.Error(t, err)
}

func TestPoolChoser_GetConnectionForPing_NoMultiplex(t *testing.T) {
	dc := "dc1"
	ports := freeport.MustTake(1)
	defer freeport.Return(ports)

	src := &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}

	tlsConfigurator, err := tlsutil.NewConfigurator(tlsutil.Config{}, nil)
	require.NoError(t, err)

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ports[0]))
	require.NoError(t, err)
	defer l.Close()

	go func() {
		canMultiplex := func(_, _ string) bool {
			return false
		}
		p := NewPoolChoser(dc, src, tlsConfigurator, nil, canMultiplex)
		conn, err := p.GetConnectionForPing(dc, l.Addr().String())
		require.NoError(t, err)
		_, err = conn.Write([]byte{MAGIC})
		require.NoError(t, err)
		conn.Close()
	}()
	conn, err := l.Accept()
	require.NoError(t, err)
	defer conn.Close()

	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{byte(pool.RPCConsul)}, buf)

	buf = make([]byte, 1)
	_, err = conn.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{MAGIC}, buf)
	_, err = conn.Read(buf)
	require.Error(t, err)
}

func TestPoolChoser_GetConnection_WithMultiplex(t *testing.T) {
	dc := "dc1"
	ports := freeport.MustTake(1)
	defer freeport.Return(ports)

	src := &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}

	tlsConfigurator, err := tlsutil.NewConfigurator(tlsutil.Config{}, nil)
	require.NoError(t, err)

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ports[0]))
	require.NoError(t, err)
	defer l.Close()

	go func() {
		canMultiplex := func(_, _ string) bool {
			return true
		}
		p := NewPoolChoser(dc, src, tlsConfigurator, testutil.Logger(t).StandardLogger(nil), canMultiplex)
		conn, err := p.GetConnection(dc, l.Addr().String())
		require.NoError(t, err)
		_, err = conn.Write([]byte{MAGIC})
		require.NoError(t, err)
		conn.Close()
	}()
	conn, err := l.Accept()
	require.NoError(t, err)
	defer conn.Close()

	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{byte(pool.RPCMultiplexV2)}, buf)

	server, err := yamux.Server(conn, nil)
	require.NoError(t, err)
	sub, err := server.Accept()
	require.NoError(t, err)
	defer sub.Close()
	_, err = sub.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{MAGIC}, buf)

	_, err = sub.Read(buf)
	require.Error(t, err)
}

func TestPoolChoser_GetConnection_WithSlowEndpoint(t *testing.T) {
	dc := "dc1"
	ports := freeport.MustTake(2)
	defer freeport.Return(ports)

	tlsConfigurator, err := tlsutil.NewConfigurator(tlsutil.Config{}, nil)
	require.NoError(t, err)

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ports[0]))
	require.NoError(t, err)
	defer l.Close()
	canMultiplex := func(_, _ string) bool {
		return true
	}
	p := NewPoolChoser("dc2", &net.TCPAddr{IP: net.ParseIP("0.0.0.0")}, tlsConfigurator, testutil.Logger(t).StandardLogger(nil), canMultiplex)
	connTimeoutCh := make(chan struct{})
	go func() {
		// We need to send a request to a blackhole address ( which don't answer to TCP SYN)
		// to get tcp timeout behaviour, this address is part of a non routable IPv4 block
		// There is a chance this address can be used in a private network which will lead
		// to this test failing, but there is no assigned black hole address for IPv4
		const blackholeAddress = "10.255.255.1"
		_, err := p.GetConnection(dc, fmt.Sprintf("%s:%d", blackholeAddress, ports[1]))
		require.Error(t, err)
		require.Contains(t, err.Error(), "i/o timeout")
		close(connTimeoutCh)
		// should hang for a while
	}()
	time.Sleep(100 * time.Millisecond)
	ch := make(chan struct{})
	go func() {
		conn, err := p.GetConnection(dc, l.Addr().String())
		require.NoError(t, err)
		_, err = conn.Write([]byte{MAGIC})
		require.NoError(t, err)
		conn.Close()
		close(ch)
	}()

	timeout := time.After(10 * time.Millisecond)
	select {
	case <-timeout:
		t.Fatal("timed out")
	case <-connTimeoutCh:
		t.Fatal("should not timeout, too soon")
	case <-ch:
	}
	conn, err := l.Accept()
	require.NoError(t, err)
	defer conn.Close()

	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{byte(pool.RPCMultiplexV2)}, buf)

	server, err := yamux.Server(conn, nil)
	require.NoError(t, err)
	sub, err := server.Accept()
	require.NoError(t, err)
	defer sub.Close()
	_, err = sub.Read(buf)
	require.NoError(t, err)
	require.Equal(t, []byte{MAGIC}, buf)

	_, err = sub.Read(buf)
	require.Error(t, err)

	// wait for the other connection to timeout
	<-connTimeoutCh
}
