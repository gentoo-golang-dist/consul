// +build consulent

package consul

import (
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/armon/go-metrics/prometheus"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/router"
	"github.com/hashicorp/consul/agent/structs"
)

const serfLANSegmentSnapshot = "serf/local-segment-%s.snapshot"

var SegmentOSSSummaries []prometheus.SummaryDefinition

// LANMembersAllSegments returns members from all segments.
func (s *Server) LANMembersAllSegments() ([]serf.Member, error) {
	members := s.LANMembers()
	for _, segment := range s.segmentLAN {
		for _, member := range segment.Members() {
			// Only add servers from the default segment so they
			// don't show up multiple times.
			if ok, _ := metadata.IsConsulServer(member); ok {
				continue
			}
			members = append(members, member)
		}
	}
	return members, nil
}

// LANSegmentMembers is used to return the members of the given LAN segment.
func (s *Server) LANSegmentMembers(name string) ([]serf.Member, error) {
	if name == "" {
		return s.LANMembers(), nil
	}

	if segment, ok := s.segmentLAN[name]; ok {
		return segment.Members(), nil
	}

	return nil, fmt.Errorf("segment %q not found", name)
}

// LANSegmentAddr is used to return the address used for the given LAN segment.
func (s *Server) LANSegmentAddr(name string) string {
	for _, segment := range s.config.Segments {
		if segment.Name == name {
			conf := segment.SerfConfig.MemberlistConfig
			return fmt.Sprintf("%s:%d", conf.BindAddr, conf.BindPort)
		}
	}

	return fmt.Sprintf("%s:%d", s.config.SerfLANConfig.MemberlistConfig.BindAddr,
		s.config.SerfLANConfig.MemberlistConfig.BindPort)
}

// setupSegmentRPC sets up the RPC listeners for any segments that require them.
func (s *Server) setupSegmentRPC() (map[string]net.Listener, error) {
	listeners := make(map[string]net.Listener)

	for _, segment := range s.config.Segments {
		if segment.RPCAddr == nil {
			continue
		}

		ln, err := net.ListenTCP("tcp", segment.RPCAddr)
		if err != nil {
			return nil, err
		}

		listeners[segment.Name] = ln
	}

	return listeners, nil
}

// setupSegments makes a new Serf instance for each defined network segment.
func (s *Server) setupSegments(config *Config, port int, rpcListeners map[string]net.Listener) error {
	for i, segment := range config.Segments {
		snapshotPath := fmt.Sprintf(serfLANSegmentSnapshot, segment.Name)
		listener := s.Listener
		if l, ok := rpcListeners[segment.Name]; ok {
			listener = l
		}

		mgr, err := s.setupSerf(segment.SerfConfig, s.eventChLAN, snapshotPath, false, port, segment.Name, listener)
		if err != nil {
			return fmt.Errorf("failed to start LAN Serf segment %q: %v", segment.Name, err)
		}

		if config.Segments[i].Port == 0 {
			config.Segments[i].Port = segment.SerfConfig.MemberlistConfig.BindPort
			if config.Segments[i].Port == 0 {
				return fmt.Errorf("failed to get dynamic bind port for Serf LAN segment %q", segment.Name)
			}
		}

		s.segmentLAN[segment.Name] = mgr
		s.logger.Info("Started listener for LAN segment",
			"name", segment.Name,
			"address", fmt.Sprintf("%s:%d", segment.Bind, segment.SerfConfig.MemberlistConfig.BindPort),
		)
	}

	return nil
}

// legacyGetSegmentAddrFn returns the advertised network segment address.
// Network segment configuration used to be stored in serf tags. Getting them
// from these maps is the old way, which we do in case there are servers doing
// that.
func legacyGetSegmentAddrFn(segmentName string) router.FloodAddrFn {
	return func(serverData *metadata.Server) (string, error) {
		host, ok := serverData.SegmentAddrs[segmentName]
		if !ok || host == "" {
			return "", fmt.Errorf("server not found: %s", serverData.Addr.String())
		}
		port, ok := serverData.SegmentPorts[segmentName]
		if !ok || port == 0 {
			return "", fmt.Errorf("port not found for server: %s", serverData.Addr.String())
		}
		return net.JoinHostPort(host, strconv.Itoa(port)), nil
	}
}

// minNetworkSegmentRPCVersion is the minimum version in order to support
// multiplexed network area connections.
var minSegmentAddrRPCVersion = version.Must(version.NewVersion("1.7.3"))

// getSegmentAddrFn returns a function that looks up the host:ip from a
// particular server for a network segment. Even taking into account the old
// way in case another server still advertises network areas via serf tags and
// doesn't provide the RPC endpoint.
func (s *Server) getSegmentAddrFn(segmentName string) router.FloodAddrFn {
	legacyFn := legacyGetSegmentAddrFn(segmentName)
	return func(serverData *metadata.Server) (string, error) {

		// This error is ignored because this is only to check if there
		// is a server advertising its network segments via serf tags.
		// If it finds something however it is being returned.
		if addr, err := legacyFn(serverData); err == nil {
			return addr, nil
		}

		// checks to see if the server meets the version requirement to
		// be able to answer the RPC.
		if !serverData.Build.GreaterThanOrEqual(minSegmentAddrRPCVersion) {
			return "", fmt.Errorf("server not found for %s", serverData.Addr.String())
		}

		req := structs.SegmentAddrRequest{
			Datacenter: "dc1",
			Segment:    segmentName,
		}

		var reply string
		if err := s.connPool.RPC(s.config.Datacenter, serverData.Name, serverData.Addr, "Operator.SegmentAddr", &req, &reply); err != nil {
			return "", err
		}
		if reply == "" {
			return "", fmt.Errorf("server not found for %s", serverData.Addr.String())
		}

		return reply, nil
	}
}

// floodSegments starts a flood joiner for each network segment.
func (s *Server) floodSegments(config *Config) {
	for _, segment := range config.Segments {
		go s.Flood(s.getSegmentAddrFn(segment.Name), s.segmentLAN[segment.Name])
	}
}

func serfMemberPartitionOrDefault(member serf.Member) string {
	return structs.PartitionOrDefault(member.Tags["ap"])
}

func getSerfMemberEnterpriseMeta(member serf.Member) *structs.EnterpriseMeta {
	return structs.NodeEnterpriseMetaInPartition(
		serfMemberPartitionOrDefault(member),
	)
}

// reconcile is used to reconcile the differences between Serf membership and
// what is reflected in our strongly consistent store. Mainly we need to ensure
// all live nodes are registered, all failed nodes are marked as such, and all
// left nodes are de-registered.
func (s *Server) reconcile() (err error) {
	defer metrics.MeasureSince([]string{"consul", "leader", "reconcile"}, time.Now())
	defer metrics.MeasureSince([]string{"leader", "reconcile"}, time.Now())

	// This version reconciles across all the segments, unlike the OSS
	// version. Note that LANMembersAllSegments *won't* return the
	// servers multiple times (only for the default segment), so this should
	// be robust to spurious server events in other segments.
	//
	// NOTE: this should cover all nodes in all partitions as well.
	members, err := s.LANMembersAllSegments()
	if err != nil {
		return err
	}

	// TODO(partitions): feature check somehow?

	// For multiple segments it's possible to have a member that has left
	// one segment and is alive in another. We give priority to alive ones
	// so that we don't flap for that case.
	var (
		// maps are <partition> -> <node> -> <here?>
		knownMembers = make(map[string]map[string]struct{})
		aliveMembers = make(map[string]map[string]struct{})
	)
	for _, member := range members {
		partition := serfMemberPartitionOrDefault(member)

		knownMembersInPart, ok := knownMembers[partition]
		if !ok {
			knownMembersInPart = make(map[string]struct{})
			knownMembers[partition] = knownMembersInPart
		}
		aliveMembersInPart, ok := aliveMembers[partition]
		if !ok {
			aliveMembersInPart = make(map[string]struct{})
			aliveMembers[partition] = aliveMembersInPart
		}

		knownMembersInPart[member.Name] = struct{}{}
		if member.Status == serf.StatusAlive {
			aliveMembersInPart[member.Name] = struct{}{}
		}
	}

	// Now we can reconcile, skipping non-alive statuses if that member is
	// alive in some segment.
	for _, member := range members {
		partition := serfMemberPartitionOrDefault(member)

		_, knownAlive := aliveMembers[partition][member.Name]
		if knownAlive && (member.Status != serf.StatusAlive) {
			continue
		}
		if err := s.reconcileMember(member); err != nil {
			return err
		}
	}

	// Iterate over all known partitions and reconcile each one, even if we
	// have no known members so that they get cleaned up properly.
	state := s.fsm.State()
	_, partitions, err := state.PartitionList(nil)
	if err != nil {
		return fmt.Errorf("error listing partitions during reconcile: %w", err)
	}

	for _, partition := range partitions {
		if _, ok := knownMembers[partition.Name]; !ok {
			knownMembers[partition.Name] = make(map[string]struct{})
		}
	}

	// Reconcile any members that have been reaped while we were not the leader.
	for partition, knownMembersInPart := range knownMembers {
		if err := s.reconcileReaped(knownMembersInPart, structs.NodeEnterpriseMetaInPartition(partition)); err != nil {
			return fmt.Errorf("error reconciling reaped members in partition=%q: %w", partition, err)
		}
	}
	return nil
}
