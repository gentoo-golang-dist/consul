// +build consulent

package consul

import (
	"net"
	"sync"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/consul/area"
	"github.com/hashicorp/consul/agent/license"
	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/serf/serf"
	"golang.org/x/time/rate"
)

var (
	// minMultiDCConnectVersion is the minimum version in order to support multi-DC Connect
	// features.
	minMultiDCConnectVersion = version.Must(version.NewVersion("1.4.0"))
)

type EnterpriseServer struct {
	// gossipNetwork uses the RPC multiplexer to run virtual tagged gossip
	// networks in support of areas on Consul Enterprise.
	gossipNetwork *area.Network

	// Manages the Consul License
	licenseManager *license.LicenseManager

	// State for enterprise leader logic
	enterpriseLeaderLock    sync.RWMutex
	enterpriseLeaderEnabled bool
	enterpriseLeaderCh      chan struct{}

	// State for whether this datacenter is acting as a secondary CA.
	enterpriseActingSecondaryCA   bool
	enterpriseActingSecondaryLock sync.RWMutex

	// Replicator for Namespaces
	namespaceReplicator *Replicator

	// this rate limiter is used by the namespace replication routines
	// to periodically re-send the deletion completion status updates
	// when the primary has yet to fully remove a namespace. This
	// is needed because the RPC to update the status could fail
	// during deferred deletion and we need to ensure that  the
	// updates are seen at some point or else the primary may
	// never delete the namespace.
	namespaceDeletionStatusLimiter *rate.Limiter
}

func (s *Server) initEnterprise() error {
	// Add in the gossip network (we keep this out of the above to avoid
	// merge issues from the OSS side).
	dialer := &GossipDialer{pool: s.connPool}
	gn, err := area.NewNetwork(s.config.Datacenter, dialer)
	if err != nil {
		return err
	}
	s.gossipNetwork = gn
	dialer.tlsFunc = gn.TLSEnabled

	if err := s.initLicensing(); err != nil {
		return err
	}

	if err := s.initNamespaceReplicator(); err != nil {
		return err
	}

	// only allow 5 updates per minute (burst to 10) - under normal
	// circumstances the RPCs limited with this are completely unnecessary
	// as the deferred deletion routine has already notified the
	// primary datacenter about the deletions completion. Only in
	// failure scenarios when those RPCs were failing should we actually
	// need to perform these so its fine that the rate is very low.
	s.namespaceDeletionStatusLimiter = rate.NewLimiter(5.0/60.0, 10)
	return nil
}

func (s *Server) startEnterprise() error {
	if err := s.startLicensing(); err != nil {
		return err
	}

	// Start gossip area syncing (enterprise only).
	go s.syncGossip()

	return nil
}

func (s *Server) handleEnterpriseUserEvents(event serf.UserEvent) bool {
	if event.Name == license.LicenseUpdateEvent {
		// just ignore these events but "handle" them so as we dont end up logging warnings
		return true
	}
	return false
}

func (s *Server) handleEnterpriseRPCConn(rtype pool.RPCType, conn net.Conn, isTLS bool) bool {
	if rtype == pool.RPCGossip {
		s.handleGossipConn(conn)
		return true
	}

	return false
}

func (s *Server) enterpriseStats() map[string]map[string]string {
	var stats map[string]map[string]string

	lstats := s.licenseStats()
	if lstats != nil {
		stats = make(map[string]map[string]string)

		stats["license"] = lstats
	}

	return stats
}

func (s *Server) handleEnterpriseLeave() {
	for _, id := range s.gossipNetwork.ListAreas() {
		serf, ok := s.gossipNetwork.GetArea(id)
		if !ok {
			s.logger.Printf("[DEBUG] consul: failed to get area %s", id)
			continue
		}
		if err := serf.Leave(); err != nil {
			s.logger.Printf("[ERR] consul: failed to leave area %s: %v", id, err)
		}
	}
}

func (s *Server) establishEnterpriseLeadership() error {
	if err := s.initLeaderNamespaces(); err != nil {
		return err
	}

	s.startNamespaceDeferredDeletion()
	s.startNamespaceReplication()
	return nil
}

func (s *Server) revokeEnterpriseLeadership() error {
	s.stopNamespaceReplication()
	s.stopNamespaceDeferredDeletion()
	return nil
}

func (s *Server) validateEnterpriseRequest(entMeta *structs.EnterpriseMeta, write bool) error {
	if entMeta.NamespaceOrDefault() != agentpb.NamespaceDefaultName {
		if err := s.FeatureCheck(license.FeatureNamespaces, false, true); err != nil && write {
			return err
		}
	}
	return nil
}
