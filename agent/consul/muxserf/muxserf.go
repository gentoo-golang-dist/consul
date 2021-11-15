//go:build consulent
// +build consulent

package muxserf

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-multierror"
	"github.com/hashicorp/memberlist"
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/structs"
)

// Transport handles doing the primary listening for multiplexed gossip
// traffic, checking for packet/stream headers and dispatching to the correct
// per-partition serf gossip pool on the fly.
//
// Note that this is not a memberlist.Transport.
type Transport struct {
	transport *memberlist.NetTransport
	logger    hclog.Logger

	cancelFunc context.CancelFunc

	shutdownLock sync.Mutex
	shutdown     bool

	serfMap     map[string]*serfPartition
	serfMapLock sync.Mutex // TODO: RWMutex
}

// NewTransport creates a Transport from an existing transport and kicks off
// the dispatch machinery.
func NewTransport(transport *memberlist.NetTransport, logger hclog.Logger) *Transport {
	ctx, cancel := context.WithCancel(context.Background())

	mux := &Transport{
		transport:  transport,
		logger:     logger,
		cancelFunc: cancel,
		serfMap:    make(map[string]*serfPartition),
	}

	go mux.streamListen(ctx)
	go mux.packetListen(ctx)

	return mux
}

func (t *Transport) packetListen(ctx context.Context) {
	for {
		var packet *memberlist.Packet
		select {
		case packet = <-t.transport.PacketCh():
		case <-ctx.Done():
			return
		}

		buf, partition, err := memberlist.RemoveLabelHeaderFromPacket(packet.Buf)
		if err != nil {
			t.logger.Warn("failed to inspect gossip packet for partition", "from", memberlist.LogAddress(packet.From), "error", err)
			continue
		}

		serfPart := t.serfForPartition(partition)
		if serfPart == nil {
			t.logger.Warn("discarding message with unknown partition", "partition", partition, "from", memberlist.LogAddress(packet.From))
			continue
		}

		packetDup := *packet
		packetDup.Buf = buf

		select {
		case serfPart.transport.packetCh <- &packetDup:
		case <-ctx.Done():
			return
		}
	}
}

func (t *Transport) streamListen(ctx context.Context) {
	for {
		select {
		case conn := <-t.transport.StreamCh():
			go t.handleStreamConn(ctx, conn)
		case <-ctx.Done():
			return
		}
	}
}

func (t *Transport) handleStreamConn(ctx context.Context, conn net.Conn) {
	// NOTE: be careful with conn.Close in this method, since we want the child to do the closing like normal

	newConn, partition, err := memberlist.RemoveLabelHeaderFromStream(conn)
	if err != nil {
		t.logger.Error("failed to receive partitioned stream", "from", memberlist.LogConn(conn), "error", err)
		conn.Close()
		return
	}

	serfPart := t.serfForPartition(partition)
	if serfPart == nil {
		t.logger.Warn("discarding stream with unknown partition", "partition", partition, "from", memberlist.LogConn(conn))
		conn.Close()
		return
	}

	select {
	case serfPart.transport.streamCh <- newConn:
	case <-ctx.Done():
		return
	}
}

func (t *Transport) Shutdown() error {
	t.shutdownLock.Lock()
	wasShutdown := t.shutdown
	t.shutdown = true
	t.shutdownLock.Unlock()
	if wasShutdown {
		return nil
	}

	// At this point no external changes can happen to the map.

	var merr error

	// Stop listening on the port completely.
	if err := t.transport.Shutdown(); err != nil {
		merr = multierror.Append(merr, fmt.Errorf("error while shutting down transport: %w", err))
	}

	// We need the message ferrying workers around for
	// NetTransport.Shutdown() above to work so now that's
	// complete we don't need them anymore.
	t.cancelFunc()

	// Shutdown but do not remove the pools.
	for _, name := range t.ListSerfPartitions() {
		if sp, ok := t.GetSerfPartition(name); ok {
			if err := sp.Shutdown(); err != nil {
				merr = multierror.Append(merr, fmt.Errorf("serf partition %q failed to shutdown: %w", name, err))
			}
		}
	}

	return merr
}

func (t *Transport) ListSerfPartitions() []string {
	t.serfMapLock.Lock()
	defer t.serfMapLock.Unlock()

	out := make([]string, 0, len(t.serfMap))
	for name := range t.serfMap {
		out = append(out, name)
	}
	return out
}

func (t *Transport) GetSerfPartition(name string) (*serf.Serf, bool) {
	name = structs.PartitionOrDefault(name)

	t.serfMapLock.Lock()
	defer t.serfMapLock.Unlock()

	if sp, ok := t.serfMap[name]; ok {
		return sp.gossip, true
	}
	return nil, false
}

func (t *Transport) serfForPartition(name string) *serfPartition {
	name = structs.PartitionOrDefault(name)

	t.serfMapLock.Lock()
	defer t.serfMapLock.Unlock()

	return t.serfMap[name]
}

func (t *Transport) isShutdown() bool {
	t.shutdownLock.Lock()
	defer t.shutdownLock.Unlock()
	return t.shutdown
}

var errAlreadyShutdown = errors.New("muxserf: transport is already shutdown")

func (t *Transport) RemoveSerfPartition(name string) error {
	if t.isShutdown() {
		return errAlreadyShutdown
	}

	name = structs.PartitionOrDefault(name)

	if structs.IsDefaultPartition(name) {
		return fmt.Errorf("serf partition %q cannot be removed", name)
	}

	t.serfMapLock.Lock()
	sp, ok := t.serfMap[name]
	delete(t.serfMap, name)
	t.serfMapLock.Unlock()
	if !ok {
		return nil
	}

	if err := sp.Shutdown(); err != nil {
		return fmt.Errorf("serf partition %q failed to shutdown: %w", name, err)
	}

	return nil
}

func (t *Transport) AddSerfPartition(
	config *serf.Config,
	name string,
	createFn func(*serf.Config, string) (*serf.Serf, error),
) (*serf.Serf, error) {
	if t.isShutdown() {
		return nil, errAlreadyShutdown
	}

	t.serfMapLock.Lock()
	defer t.serfMapLock.Unlock()

	name = structs.PartitionOrDefault(name)

	// Ensure this doesn't blow away an existing partition.
	if _, ok := t.serfMap[name]; ok {
		return nil, fmt.Errorf("serf partition %q already exists", name)
	}

	// Create a shim wrapper around the shared transport as part of gossip
	// routing.
	pt := &partitionTransport{
		NodeAwareTransport: t.transport,
		packetCh:           make(chan *memberlist.Packet),
		streamCh:           make(chan net.Conn),
	}
	config.MemberlistConfig.Transport = pt

	// When memberlist uses this transport it should expect labels to be
	// present, but should not expect inbound traffic to have a label (since
	// the router stripped them already).
	config.MemberlistConfig.Label = PartitionToGossipLabel(name)
	config.MemberlistConfig.SkipInboundLabelCheck = true

	// Actually create this.
	s, err := createFn(config, name)
	if err != nil {
		return nil, fmt.Errorf("error creating serf instance for partition %q: %w", name, err)
	}

	sp := &serfPartition{
		name:      name,
		transport: pt,
		gossip:    s,
	}

	t.serfMap[name] = sp

	return s, nil
}

type serfPartition struct {
	name      string
	transport *partitionTransport
	gossip    *serf.Serf
}

func (s *serfPartition) Shutdown() error {
	return s.gossip.Shutdown()
}

// partitionTransport is an implementation detail of Transport. This is the
// transport passed off to real memberlist gossip implementations per
// partition.
type partitionTransport struct {
	packetCh chan *memberlist.Packet
	streamCh chan net.Conn

	// NodeAwareTransport is embedded here to primarily share the I/O functions
	// related to the primary transport between all of the partitions.
	memberlist.NodeAwareTransport
}

var _ memberlist.NodeAwareTransport = (*partitionTransport)(nil)

// PacketCh implements Transport
func (t *partitionTransport) PacketCh() <-chan *memberlist.Packet {
	return t.packetCh
}

// StreamCh implements Transport
func (t *partitionTransport) StreamCh() <-chan net.Conn {
	return t.streamCh
}

// Shutdown implements Transport. This does nothing because shutting down a
// single partition this way does not impact the behavior of the shared
// transport.
func (t *partitionTransport) Shutdown() error {
	return nil
}

func PartitionToGossipLabel(partition string) string {
	if structs.IsDefaultPartition(partition) {
		return ""
	}
	return partition
}
