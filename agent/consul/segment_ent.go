// +build consulent

package consul

import (
	"fmt"
	"net"
	"time"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/serf/serf"
)

const serfLANSegmentSnapshot = "serf/local-segment-%s.snapshot"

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

// floodSegments starts a flood joiner for each network segment.
func (s *Server) floodSegments(config *Config) {
	for _, segment := range config.Segments {
		name := segment.Name
		addrFn := func(s *metadata.Server) (string, error) {
			addr, ok := s.SegmentAddrs[name]
			if !ok || addr == "" {
				return "", fmt.Errorf("server not found", "server", s.Addr.String())
			}
			port, ok := s.SegmentPorts[name]
			if !ok || port == 0 {
				return "", fmt.Errorf("port not found", "server", s.Addr.String())
			}
			// If we have an IPv6 address, we should add brackets,
			// single dstSerf.Join expects that.
			if ip := net.ParseIP(addr); ip != nil {
				if ip.To4() == nil {
					addr = fmt.Sprintf("[%s]", addr)
				}
			} else {
				return "", fmt.Errorf("failed to parse IP", "ip", addr)
			}
			return fmt.Sprintf("%s:%d", addr, port), nil
		}
		go s.Flood(addrFn, s.segmentLAN[name])
	}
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
	members, err := s.LANMembersAllSegments()
	if err != nil {
		return err
	}

	// For multiple segments it's possible to have a member that has left
	// one segment and is alive in another. We give priority to alive ones
	// so that we don't flap for that case.
	knownMembers := make(map[string]struct{}, len(members))
	aliveMembers := make(map[string]struct{}, len(members))
	for _, member := range members {
		knownMembers[member.Name] = struct{}{}
		if member.Status == serf.StatusAlive {
			aliveMembers[member.Name] = struct{}{}
		}
	}

	// Now we can reconcile, skipping non-alive statuses if that member is
	// alive in some segment.
	for _, member := range members {
		_, knownAlive := aliveMembers[member.Name]
		if knownAlive && (member.Status != serf.StatusAlive) {
			continue
		}
		if err := s.reconcileMember(member); err != nil {
			return err
		}
	}

	// Reconcile any members that have been reaped while we were not the
	// leader.
	return s.reconcileReaped(knownMembers)
}
