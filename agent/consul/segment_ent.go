//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"net"
	"strconv"

	"github.com/armon/go-metrics/prometheus"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/router"
	"github.com/hashicorp/consul/agent/structs"
)

const serfLANSegmentSnapshot = "serf/local-segment-%s.snapshot"

var SegmentOSSSummaries []prometheus.SummaryDefinition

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

// LANSegments returns a map of LAN segments by name.
func (s *Server) LANSegments() map[string]*serf.Serf {
	segments := make(map[string]*serf.Serf, len(s.segmentLAN)+1)
	segments[""] = s.serfLAN
	for name, segment := range s.segmentLAN {
		segments[name] = segment
	}

	return segments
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
func (s *Server) setupSegments(config *Config, rpcListeners map[string]net.Listener) error {
	for i, segment := range config.Segments {
		snapshotPath := fmt.Sprintf(serfLANSegmentSnapshot, segment.Name)
		listener := s.Listener
		if l, ok := rpcListeners[segment.Name]; ok {
			listener = l
		}

		mgr, _, err := s.setupSerf(setupSerfOptions{
			Config:       segment.SerfConfig,
			EventCh:      s.eventChLAN,
			SnapshotPath: snapshotPath,
			Listener:     listener,
			WAN:          false,
			Segment:      segment.Name,
			Partition:    "",
		})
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
