//go:build consulent
// +build consulent

package consul

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/memberlist"
	"github.com/hashicorp/serf/serf"
	"golang.org/x/time/rate"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/area"
	"github.com/hashicorp/consul/agent/consul/muxserf"
	"github.com/hashicorp/consul/agent/grpc-internal/services/partition"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	cv "github.com/hashicorp/consul/version"
)

var (
	// minMultiDCConnectVersion is the minimum version in order to support multi-DC Connect
	// features.
	minMultiDCConnectVersion = version.Must(version.NewVersion("1.4.0"))

	// minNetworkAreaMultiplexedConnectionsVersion is the minimum version in order to support
	// multiplexed network area connections.
	minNetworkAreaMultiplexedConnectionsVersion = version.Must(version.NewVersion("1.7.3"))
)

type EnterpriseServer struct {
	// segmentLAN maps segment names to their Serf cluster
	segmentLAN map[string]*serf.Serf

	// gossipNetwork uses the RPC multiplexer to run virtual tagged gossip
	// networks in support of areas on Consul Enterprise.
	gossipNetwork *area.Network

	// gossipPartitions multiplexes LAN gossip for various partitions over the
	// same port.
	gossipPartitions *muxserf.Transport

	// Manages the Consul License
	licenseManager *licensemanager.LicenseManager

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

	// dcSupportsNamespaces is used to determine whether we can
	// replicate namespaced data or not. All servers in the local
	// DC must be on a version of Consul enterprise supporting Namespaces
	// before this will get enabled.
	dcSupportsNamespaces int32

	partitionBackend partition.Backend

	// wanFederationPartitionToggleTestingHookFn exclusively exists for testing
	// purposes.
	wanFederationPartitionToggleTestingHookFn func()
}

// canMultiplex checks server for correct version for connection multiplexing.
// dc is not necessarily the datacenter the connection goes to, but the
// identifier for the network connection. Because of that the dc and the local
// dc have to be searched for this particular address
func (s *Server) canMultiplex(dc, addr string) bool {
	m := s.router.GetServerMetadataByAddr(dc, addr)
	if m == nil {
		if m = s.router.GetServerMetadataByAddr(s.config.Datacenter, addr); m == nil {
			return false
		}
	}
	return m.Build.GreaterThanOrEqual(minNetworkAreaMultiplexedConnectionsVersion)
}

const serfLANPartitionSnapshot = "serf/local-partition-%s.snapshot"

// setupSerfLAN is used to setup and initialize a Serf for the LAN
func (s *Server) setupSerfLAN(config *Config) error {
	configLAN := config.SerfLANConfig

	memberlistLogger := s.logger.
		NamedIntercept(logging.Memberlist).
		NamedIntercept(logging.LAN)

	// first create the primary listener
	nt, err := memberlist.NewNetTransport(&memberlist.NetTransportConfig{
		BindAddrs:    []string{configLAN.MemberlistConfig.BindAddr},
		BindPort:     configLAN.MemberlistConfig.BindPort,
		Logger:       memberlistLogger.StandardLogger(&hclog.StandardLoggerOptions{InferLevels: true}),
		MetricLabels: []metrics.Label{{Name: "network", Value: "lan"}},
	})
	if err != nil {
		return err
	}

	s.gossipPartitions = muxserf.NewTransport(nt, memberlistLogger)

	// Ensure the default partition/segment is created.
	configDefault := CloneSerfLANConfig(s.config.SerfLANConfig)
	s.serfLAN, err = s.gossipPartitions.AddSerfPartition(configDefault, pbpartition.DefaultName, s.setupPartitionedSerf)
	if err != nil {
		return fmt.Errorf("failed to add default serf partition: %w", err)
	}

	return nil
}

func (s *Server) shutdownSerfLAN() {
	if s.gossipPartitions != nil {
		err := s.gossipPartitions.Shutdown()
		if err != nil {
			s.logger.Error("failed to shutdown serf for partitions", "error", err)
		}
	}
	for segment, cluster := range s.segmentLAN {
		err := cluster.Shutdown()
		if err != nil {
			s.logger.Error("failed to shutdown serf for segment", "segment", segment, "error", err)
		}
	}
}

func (s *Server) initEnterprise(deps Deps) error {
	if deps.LicenseManager == nil {
		return fmt.Errorf("deps does not include an initialized license manager")
	}

	s.licenseManager = deps.LicenseManager

	logger := s.logger.StandardLogger(&hclog.StandardLoggerOptions{InferLevels: true})
	pool := area.NewPoolChoser(s.config.Datacenter, s.config.RPCSrcAddr, s.tlsConfigurator, logger, s.canMultiplex)
	s.segmentLAN = make(map[string]*serf.Serf, len(s.config.Segments))
	s.gossipNetwork = area.NewNetwork(s.config.Datacenter, pool)
	s.partitionBackend = NewPartitionBackend(s, deps.GRPCConnPool)
	s.wanMembershipNotifyCh = make(chan struct{}, 1)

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
	// Start gossip area syncing (enterprise only).
	go s.syncGossip()

	// Start gossip partition syncing (enterprise only)
	go s.syncLoopGossipPartitions(&lib.StopChannelContext{StopCh: s.shutdownCh})

	// during a restart (not a reload) the license may be changed so we must
	// send out the notification. We cannot rely on the license manager to trigger
	// the notification at this point in time because the license was set before
	// serf was initialized or the Server was created. So at the point in time
	// that the manager triggered the event it was unable to tell this Server
	// to send the notification. To remedy that we are going to send out
	// the notification now that the Server is up and serf is initialized.
	s.NotifyLicenseUpdate()

	return nil
}

func (s *Server) handleEnterpriseUserEvents(event serf.UserEvent) bool {
	if event.Name == licenseUpdateEvent {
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

func (s *Server) handleEnterpriseNativeTLSConn(alpnProto string, conn net.Conn) bool {
	if alpnProto == pool.ALPN_RPCGossip {
		s.handleGossipConn(conn)
		return true
	}
	return false
}

func (s *Server) handleEnterpriseLeave() {
	for _, id := range s.gossipNetwork.ListAreas() {
		serf, ok := s.gossipNetwork.GetArea(id)
		if !ok {
			s.logger.Debug("failed to get area", "area", id)
			continue
		}
		if err := serf.Leave(); err != nil {
			s.logger.Error("failed to leave area", "area", id, "error", err)
		}
	}

	for name, segment := range s.segmentLAN {
		if err := segment.Leave(); err != nil {
			s.logger.Error("failed to leave segment", "segment", name, "error", err)
		}
	}

	for _, name := range s.gossipPartitions.ListSerfPartitions() {
		if acl.IsDefaultPartition(name) {
			// Already handled by serfLAN.Leave()
			continue
		}
		serf, ok := s.gossipPartitions.GetSerfPartition(name)
		if !ok {
			s.logger.Debug("failed to get serf partition", "partition", name)
			continue
		}
		if err := serf.Leave(); err != nil {
			s.logger.Error("failed to leave serf partition", "partition", name, "error", err)
		}
	}
}

const (
	gossipFeatureFlagNamespaces      = "ns"
	gossipFeatureFlagAdminPartitions = "admpart"
)

type serversFeatureState struct {
	featureName string
	featureFlag string

	// supported indicates whether every processed server supports the feature
	supported bool

	// found indicates that at least one server was processed
	found bool
}

func (s *serversFeatureState) update(srv *metadata.Server) bool {
	if srv.Status != serf.StatusAlive && srv.Status != serf.StatusFailed {
		// they are left or something so regardless we treat these servers as meeting
		// the version requirement
		return true
	}

	// mark that we processed at least one server
	s.found = true

	if enabled, ok := srv.FeatureFlags[s.featureFlag]; ok && enabled == 1 {
		return true
	}

	// mark that at least one server does not support the feature
	s.supported = false

	// prevent continuing server evaluation
	return false
}

func (s *Server) DatacenterSupportsNamespaces() bool {
	return s.DatacenterSupportsFeature(serversFeatureState{
		featureName: "namespaces",
		featureFlag: gossipFeatureFlagNamespaces,
	}, &s.dcSupportsNamespaces, true)
}

func (s *Server) DatacenterSupportsFeature(state serversFeatureState, supported *int32, checkPrimaryDC bool) bool {
	if atomic.LoadInt32(supported) != 0 {
		return true
	}

	state.supported = true
	state.found = false

	// check if they are supported in the primary dc
	if s.config.PrimaryDatacenter != s.config.Datacenter && checkPrimaryDC {
		s.router.CheckServers(s.config.PrimaryDatacenter, state.update)

		if !state.supported || !state.found {
			s.logger.Debug(fmt.Sprintf("%s are not enabled in the primary dc", state.featureName))
			return false
		}
	}

	// check the servers in the local DC
	s.router.CheckServers(s.config.Datacenter, state.update)

	// Only enable this once we are licensed
	if state.supported && state.found {
		atomic.StoreInt32(supported, 1)
		return true
	}

	s.logger.Debug("feature is not enabled in this datacenter", "feature", state.featureName, "datacenter", s.config.Datacenter)
	return false
}

func (s *Server) establishEnterpriseLeadership(ctx context.Context) error {
	if err := s.initLeaderPartitions(); err != nil {
		return err
	}
	if err := s.initLeaderNamespaces(); err != nil {
		return err
	}

	s.startNamespaceReplication(ctx)
	s.startWANSerfMembershipSync(ctx)
	s.startPartitionWANFederationToggleHelper(ctx)

	return nil
}

func (s *Server) revokeEnterpriseLeadership() error {
	s.stopPartitionWANFederationToggleHelper()
	s.stopWANSerfMembershipSync()
	s.stopNamespaceReplication()
	s.stopDeferredDeletion()
	return nil
}

func (s *Server) validateEnterpriseRequest(entMeta *acl.EnterpriseMeta, write bool) error {
	if entMeta.PartitionOrDefault() == pbpartition.WildcardName {
		return acl.ErrPartitionWildCardDisallowed
	}
	if entMeta.NamespaceOrDefault() != pbnamespace.DefaultName && entMeta.NamespaceOrDefault() != pbnamespace.WildcardName {
		if err := s.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true); err != nil && write {
			return err
		}
	}
	if entMeta.PartitionOrDefault() != pbpartition.DefaultName && entMeta.PartitionOrDefault() != pbpartition.WildcardName {
		if err := s.licenseManager.FeatureCheck(license.FeatureAdminPartitions, false, true); err != nil && write {
			return err
		}
	}
	return nil
}

func (s *Server) ensurePartitionsLicensed() error {
	if err := s.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true); err != nil {
		return err
	}
	if err := s.licenseManager.FeatureCheck(license.FeatureAdminPartitions, false, true); err != nil {
		return err
	}
	return nil
}

func (s *Server) validateEnterpriseIntentionPartition(partition string) error {
	if partition == "" || strings.EqualFold(partition, pbpartition.DefaultName) {
		return nil
	}

	if partition == structs.WildcardSpecifier {
		return errors.New("Cannot use a wildcard partition with this endpoint")
	}

	return s.licenseManager.FeatureCheck(license.FeatureAdminPartitions, false, true)
}

func (s *Server) validateEnterpriseIntentionNamespace(ns string, wildOK bool) error {
	if ns == "" || strings.EqualFold(ns, pbnamespace.DefaultName) {
		return nil
	}

	if ns == structs.WildcardSpecifier {
		if wildOK {
			return nil
		}
		return errors.New("Cannot use a wildcard namespace with this endpoint")
	}

	return s.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true)
}

func addEnterpriseSerfTags(tags map[string]string, entMeta *acl.EnterpriseMeta) {
	metadata.AddFeatureFlags(tags, gossipFeatureFlagNamespaces)
	metadata.AddFeatureFlags(tags, gossipFeatureFlagAdminPartitions)

	if partition := entMeta.PartitionOrDefault(); partition != pbpartition.DefaultName {
		tags["ap"] = partition
	}
	if cv.IsFIPS() {
		tags["fips"] = cv.GetFIPSInfo()
	}
}
