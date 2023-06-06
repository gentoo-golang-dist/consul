//go:build consulent
// +build consulent

package area

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/hashicorp/consul-net-rpc/go-msgpack/codec"
	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/memberlist"
)

// Transport provides the memberlist Transport interface for connectivity
// between servers using only their server RPC ports on a tagged virtual
// network. Each virtual network is associated with a single Serf instance.
type Transport struct {
	// logger is the server logger
	logger hclog.InterceptLogger

	// tag is used to tag outbound messages.
	tag NetworkTag

	// peerDatacenter is used to establish TLS connections, if configured.
	peerDatacenter string

	// addr is the final advertise address for this transport. This
	// is included in packet headers to facilitate replies to non-stream
	// traffic.
	addr *net.TCPAddr

	// pool is used to make new outgoing RPC connections.
	pool Pooler

	// packetCh gets incoming packets.
	packetCh chan *memberlist.Packet

	// streamCh gets incoming stream connections.
	streamCh chan net.Conn
}

// IngestPacket pulls a single packet off the conn and closes it.
// See IngestionAwareTransport.
func (t *Transport) IngestPacket(conn net.Conn, addr net.Addr, now time.Time, shouldClose bool) error {
	if shouldClose {
		defer conn.Close()
	}

	// Copy everything from the stream into packet buffer.
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, conn); err != nil {
		return fmt.Errorf("failed to read packet: %v", err)
	}

	// Check the length - it needs to have at least one byte to be a proper
	// message. This is checked elsewhere for writes coming in directly from
	// the UDP socket.
	if n := buf.Len(); n < 1 {
		return fmt.Errorf("packet too short (%d bytes) %s", n, memberlist.LogAddress(addr))
	}

	// Inject the packet.
	packet := memberlist.Packet{
		Buf:       buf.Bytes(),
		From:      addr,
		Timestamp: now,
	}
	select {
	case t.packetCh <- &packet:
		return nil
	default:
		// Apply backpressure if there are too many packets waiting to be ingested.
		return fmt.Errorf("packet ingestion queue is full (size: %d)", len(t.packetCh))
	}
}

// IngestStream hands off the conn to the transport and doesn't close it.
// See IngestionAwareTransport.
func (t *Transport) IngestStream(conn net.Conn) error {
	t.streamCh <- conn
	return nil
}

// See Transport.
func (t *Transport) FinalAdvertiseAddr(ip string, port int) (net.IP, int, error) {
	return t.addr.IP, t.addr.Port, nil
}

// See Transport.
func (t *Transport) WriteTo(b []byte, addr string) (time.Time, error) {
	a := memberlist.Address{
		Addr: addr,
		Name: "",
	}
	return t.WriteToAddress(b, a)
}

// See NodeAwareTransport.
func (t *Transport) WriteToAddress(b []byte, a memberlist.Address) (time.Time, error) {
	// Write to the address asynchronously.  Memberlist assumes UDP semantics for Packet transport
	// (i.e. non-blocking) and so it handles probes in a single synchronous goroutine.
	// Therefore, blocking on writes can significantly delay responses and make the current node
	// appear unhealthy to an increasing number of nodes.
	go func() {
		logger := t.logger.Named(logging.NetworkAreas).With("dc", t.peerDatacenter, "addr", a.Addr)

		// NOTE: we do nothing signficant with the node name for areas currently.
		conn, err := t.pool.GetConnection(t.peerDatacenter, a.Addr)
		if err != nil {
			logger.Error("failed to get connection to peer datacenter", "error", err)
			return
		}
		defer conn.Close()

		if _, err := conn.Write([]byte{byte(pool.RPCGossip)}); err != nil {
			logger.Error("failed to write gossip byte", "error", err)
			return
		}

		header := Header{
			Tag:  t.tag,
			Type: Packet,
			Addr: t.addr,
		}
		enc := codec.NewEncoder(conn, structs.MsgpackHandle)
		if err := enc.Encode(&header); err != nil {
			logger.Error("failed to encode header", "error", err)
			return
		}
		buf := bytes.NewBuffer(b)
		if _, err := io.Copy(conn, buf); err != nil {
			logger.Error("failed to copy packet", "error", err)
			return
		}
	}()

	// Grab the time after starting the write goroutine.
	// Neither memberlist nor Consul use this time. See: Memberlist.rawSendMsgPacket
	return time.Now(), nil
}

// See Transport.
func (t *Transport) PacketCh() <-chan *memberlist.Packet {
	return t.packetCh
}

// See Transport.
func (t *Transport) DialTimeout(addr string, timeout time.Duration) (net.Conn, error) {
	a := memberlist.Address{
		Addr: addr,
		Name: "",
	}
	return t.DialAddressTimeout(a, timeout)
}

// See NodeAwareTransport.
func (t *Transport) DialAddressTimeout(a memberlist.Address, timeout time.Duration) (net.Conn, error) {
	// NOTE: we do nothing signficant with the node name for areas currently.

	conn, err := t.pool.GetConnection(t.peerDatacenter, a.Addr)
	if err != nil {
		return nil, err
	}

	if _, err := conn.Write([]byte{byte(pool.RPCGossip)}); err != nil {
		return nil, err
	}

	header := Header{
		Tag:  t.tag,
		Type: Stream,
		Addr: t.addr,
	}
	enc := codec.NewEncoder(conn, structs.MsgpackHandle)
	if err := enc.Encode(&header); err != nil {
		return nil, fmt.Errorf("failed to encode header: %v", err)
	}
	return conn, nil
}

// See Transport.
func (t *Transport) StreamCh() <-chan net.Conn {
	return t.streamCh
}

// See Transport.
func (t *Transport) Shutdown() error {
	return nil
}
