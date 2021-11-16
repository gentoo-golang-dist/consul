//go:build consulent
// +build consulent

package area

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/memberlist"
	"github.com/hashicorp/serf/serf"
)

// makeTag returns the network tag for the given area. This leaves things open
// to other tag schemes in the future. Transports only care about tags, and areas
// are managed by IDs, so things aren't tied to DC names internally (though tags
// must be unique).
func (n *Network) makeTag(peerDatacenter string) NetworkTag {
	tuple := []string{n.datacenter, peerDatacenter}
	sort.Strings(tuple)
	return NetworkTag(fmt.Sprintf("dc-tuple:%s", strings.Join(tuple, ":")))
}

// AddArea registers a new network area.
func (n *Network) AddArea(logger hclog.InterceptLogger, areaID types.AreaID, peerDatacenter string, config *serf.Config) (*serf.Serf, error) {
	n.Lock()
	defer n.Unlock()

	// Ensure this doesn't step on an existing area.
	if _, ok := n.areas[areaID]; ok {
		return nil, fmt.Errorf("area with ID %q already exists", areaID)
	}
	tag := n.makeTag(peerDatacenter)
	if _, ok := n.tags[tag]; ok {
		return nil, fmt.Errorf("area with tag %q already exists", tag)
	}

	// Extract the address from the given config so it's easy to pass along
	// to the transport.
	joined := net.JoinHostPort(config.MemberlistConfig.AdvertiseAddr,
		strconv.Itoa(config.MemberlistConfig.AdvertisePort))
	addr, err := net.ResolveTCPAddr("tcp", joined)
	if err != nil {
		return nil, fmt.Errorf("failed to parse %q as IP:port: %v",
			joined, err)
	}

	// Create the transport and attach it to the given config.
	transport := &Transport{
		logger:         logger,
		tag:            tag,
		peerDatacenter: peerDatacenter,
		addr:           addr,
		pool:           n.Pool,
		streamCh:       make(chan net.Conn),

		// packetCh is buffered to avoid accumulating an unbounded amount of
		// goroutines when packet ingestion slows down. The 512 limit is a
		// conservative limit that should not be reached given that replying
		// to probes is non-blocking.
		packetCh: make(chan *memberlist.Packet, 512),
	}
	config.MemberlistConfig.Transport = transport
	cluster, err := serf.Create(config)
	if err != nil {
		return nil, err
	}

	// Register the network. It is indexed in two ways.
	ga := &gossipArea{transport, cluster}
	n.areas[areaID] = ga
	n.tags[tag] = ga
	return cluster, nil
}

// ListAreas returns all the known network area IDs.
func (n *Network) ListAreas() []types.AreaID {
	n.RLock()
	defer n.RUnlock()

	var areas []types.AreaID
	for id := range n.areas {
		areas = append(areas, id)
	}
	return areas
}

// GetArea returns the cluster for a given network area.
func (n *Network) GetArea(areaID types.AreaID) (*serf.Serf, bool) {
	n.RLock()
	defer n.RUnlock()

	if ga, ok := n.areas[areaID]; ok {
		return ga.cluster, true
	} else {
		return nil, false
	}
}

// RemoveArea deletes a network area.
func (n *Network) RemoveArea(areaID types.AreaID) error {
	n.Lock()
	defer n.Unlock()

	ga, ok := n.areas[areaID]
	if !ok {
		return nil
	}

	if err := ga.cluster.Shutdown(); err != nil {
		return fmt.Errorf("area %q failed to shutdown: %v", areaID, err)
	}

	delete(n.areas, areaID)
	delete(n.tags, ga.transport.tag)
	return nil
}
