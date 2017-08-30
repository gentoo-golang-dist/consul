// +build ent

package consul

import (
	"fmt"

	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/serf/serf"
)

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

	return ""
}

// setupSegments makes a new Serf instance for each defined network segment.
func (s *Server) setupSegments(config *Config, port int) error {
	for i, segment := range config.Segments {
		snapshotPath := fmt.Sprintf(serfLANSegmentSnapshot, segment.Name)
		wanPort := s.config.SerfWANConfig.MemberlistConfig.BindPort
		mgr, err := s.setupSerf(segment.SerfConfig, s.eventChLAN, snapshotPath, false, wanPort, segment.Name)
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
		s.logger.Printf("[INFO] consul: Started listener for LAN segment %q on %s:%d",
			segment.Name, segment.Bind, segment.SerfConfig.MemberlistConfig.BindPort)
	}

	return nil
}

// floodSegments starts a flood joiner for each network segment.
func (s *Server) floodSegments(config *Config) {
	for _, segment := range config.Segments {
		addrFn := func(s *metadata.Server) (string, bool) {
			if addr, ok := s.SegmentAddrs[segment.Name]; ok && addr != "" {
				return addr, true
			}
			return "", false
		}
		portFn := func(s *metadata.Server) (int, bool) {
			if port, ok := s.SegmentPorts[segment.Name]; ok && port > 0 {
				return port, true
			}
			return 0, false
		}
		go s.Flood(addrFn, portFn, s.segmentLAN[segment.Name])
	}
}
