// +build consulent

package area

import (
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/go-msgpack/codec"
	"github.com/hashicorp/serf/serf"
)

// NetworkTag is a strong type for a network tag.
type NetworkTag string

// TrafficType is used to identify the type of traffic flowing over a connection.
// This lets us emit it into the transport in the correct way (packets have a
// generally higher QoS expectation in terms of timely handling, so we want them
// to get injected into the right place in memberlist).
type TrafficType int

const (
	// Packet is used for small messages that have expectations of
	// quick processing, like probes.
	Packet TrafficType = iota

	// Stream is used for slow, non time critical operations like anti-
	// entropy syncs.
	Stream
)

// Header is sent along at the start of each stream in order to facilitate
// proper handling of the data via the transport on the other end.
type Header struct {
	// Tag is used to route the traffic to the appropriate transport on
	// the other side.
	Tag NetworkTag

	// Type indicates the type for this message.
	Type TrafficType

	// Addr is the address this came from; used for sending responses
	// back to packet requests. This is populated for stream requests as
	// well, but it's not currently used for those. If we didn't carry this
	// in the header, we'd only have the conn.RemoteAddr(), which isn't
	// where the server is listening for incoming connections.
	Addr *net.TCPAddr
}

// Network is used to take connections to the gossip endpoint and
// hand them off to a transport instance based on the tagged virtual
// network.
type Network struct {
	// datacenter is the datacenter for this server.
	datacenter string

	// pool is used to dial new connections.
	pool Pool

	// areas maps area IDs to gossip areas. This is used for managing areas.
	areas map[types.AreaID]*gossipArea

	// tags maps network tags to gossip areas. This is used for routing
	// incoming messages to the correct transport.
	tags map[NetworkTag]*gossipArea

	// This top-level lock covers all the internal state.
	sync.RWMutex
}

// gossipArea is the internal structure used by the gossip network to track
// areas.
type gossipArea struct {
	transport *Transport
	useTLS    bool
	cluster   *serf.Serf
}

// NewNetwork returns a new gossip network using the given connection
// pool.
func NewNetwork(datacenter string, pool Pool) (*Network, error) {
	return &Network{
		datacenter: datacenter,
		pool:       pool,
		areas:      make(map[types.AreaID]*gossipArea),
		tags:       make(map[NetworkTag]*gossipArea),
	}, nil
}

// Dispatch reads the header from the conn and dispatches it to the appropriate
// tagged gossip network. This assumes that the caller will close the connection
// if this returns an error, otherwise it will leave it up to the transport to
// decide when to close.
func (n *Network) Dispatch(conn net.Conn) error {
	n.RLock()

	// Capture the time as close as possible to the I/O.
	now := time.Now()

	// Decode the stream header.
	var header Header
	dec := codec.NewDecoder(conn, structs.MsgpackHandle)
	if err := dec.Decode(&header); err != nil {
		n.RUnlock()
		return fmt.Errorf("failed to decode request: %v", err)
	}

	// Send the stream to the transport for the tagged gossip network.
	area, ok := n.tags[header.Tag]
	if !ok {
		n.RUnlock()
		return fmt.Errorf("no area found for tag %q", header.Tag)
	}

	transport := area.transport
	// This is only really safe so long as IngestPacket and IngestStream
	// do not use anything but the streamCh and packetCh channels on
	// the transport which should be safe to use unlocked
	n.RUnlock()

	switch header.Type {
	case Packet:
		// These packets are not length-delimited so we let the transport drain and close.
		return transport.IngestPacket(conn, header.Addr, now, true)
	case Stream:
		return transport.IngestStream(conn)
	default:
		return fmt.Errorf("unknown gossip type %q", header.Type)
	}
}

// Returns whether TLS is enabled for the area associated with the given datacenter
func (n *Network) TLSEnabled(datacenter string) bool {
	tag := n.makeTag(datacenter)

	n.RLock()
	defer n.RUnlock()
	area, ok := n.tags[tag]

	if !ok {
		return false
	}

	return area.useTLS
}
