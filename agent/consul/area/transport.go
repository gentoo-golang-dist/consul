// +build consulent

package area

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-msgpack/codec"
	"github.com/hashicorp/memberlist"
)

// Transport provides the memberlist Transport interface for connectivity
// between servers using only their server RPC ports on a tagged virtual
// network. Each virtual network is associated with a single Serf instance.
type Transport struct {
	// tag is used to tag outbound messages.
	tag NetworkTag

	// peerDatacenter is used to establish TLS connections, if configured.
	peerDatacenter string

	// addr is the final advertise address for this transport. This
	// is included in packet headers to facilitate replies to non-stream
	// traffic.
	addr *net.TCPAddr

	// pool is used to make new outgoing RPC connections.
	pool Pool

	// packetCh gets incoming packets.
	packetCh chan *memberlist.Packet

	// streamCh gets incoming stream connections.
	streamCh chan net.Conn
}

// IngestPacket pulls a single packet off the conn and closes it.
func (t *Transport) IngestPacket(conn net.Conn, addr net.Addr, now time.Time) error {
	defer conn.Close()

	// Copy everything from the stream into packet buffer.
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, conn); err != nil {
		return fmt.Errorf("failed to read packet: %v", err)
	}

	// Inject the packet.
	t.packetCh <- &memberlist.Packet{
		Buf:       buf.Bytes(),
		From:      addr,
		Timestamp: now,
	}
	return nil
}

// IngestStream hands off the conn to the transport and doesn't close it.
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
	conn, err := t.pool.DialTimeout(t.peerDatacenter, addr, 10*time.Second)
	if err != nil {
		return time.Time{}, err
	}
	defer conn.Close()

	// Write a packet header followed by the body.
	header := Header{
		Tag:  t.tag,
		Type: Packet,
		Addr: t.addr,
	}
	enc := codec.NewEncoder(conn, structs.MsgpackHandle)
	if err := enc.Encode(&header); err != nil {
		return time.Time{}, fmt.Errorf("failed to encode header: %v", err)
	}
	buf := bytes.NewBuffer(b)
	if _, err := io.Copy(conn, buf); err != nil {
		return time.Time{}, fmt.Errorf("failed to copy packet: %v", err)
	}

	// Grab the time after the I/O completes, which is as good as we have
	// for an estimate of when the packet went out. Note that we especially
	// skip the time it took to make a connection, which can be quite
	// expensive with TCP and possibly TLS.
	return time.Now(), nil
}

// See Transport.
func (t *Transport) PacketCh() <-chan *memberlist.Packet {
	return t.packetCh
}

// See Transport.
func (t *Transport) DialTimeout(addr string, timeout time.Duration) (net.Conn, error) {
	conn, err := t.pool.DialTimeout(t.peerDatacenter, addr, timeout)
	if err != nil {
		return nil, err
	}

	// Write a stream header and then hand off the conn.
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
