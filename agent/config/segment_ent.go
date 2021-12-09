//go:build consulent
// +build consulent

package config

import (
	"fmt"

	"github.com/hashicorp/consul/ipaddr"
)

func (b *builder) validateSegments(rt RuntimeConfig) error {
	if !rt.ServerMode {
		// This is a client agent
		if len(rt.Segments) > 0 {
			return fmt.Errorf("segments can only be configured on server agents (server = true)")
		}

		return nil
	}

	// This is a server agent
	if rt.SegmentName != "" {
		return fmt.Errorf("segment name can only be set on client agents (server = false)")
	}
	// TODO(FFMMM) : we are raising the max segment limit from 64 to 4 * 64 = 256. We are capping this change
	// because we don't know the amount of service degradation that serf agents can experience.
	// We need to revisit to A) benchmark and find the system thresholds and B) adjust this max value appropriately
	if rt.SegmentLimit > 4*64 {
		return fmt.Errorf("cannot configure more than %d segments", 4*64)
	}
	if len(rt.Segments) > rt.SegmentLimit {
		return fmt.Errorf("cannot configure more than %d segments", rt.SegmentLimit)
	}

	// Check validity of each configured segment
	takenNames := make(map[string]struct{}, len(rt.Segments))
	takenPorts := make(map[int]string, len(rt.Segments))
	for _, s := range rt.Segments {
		if s.Name == "" {
			return fmt.Errorf("segment name cannot be empty")
		}
		if len(s.Name) > rt.SegmentNameLimit {
			return fmt.Errorf("segment[%s].name is too long. Please use %d characters or less", s.Name, rt.SegmentNameLimit)
		}
		if _, ok := takenNames[s.Name]; ok {
			return fmt.Errorf("segment[%s].name is already in use", s.Name)
		}
		takenNames[s.Name] = struct{}{}

		if s.Bind.Port <= 0 {
			return fmt.Errorf("segment[%s].port must be >0", s.Name)
		}
		if s.Bind.Port == rt.SerfPortLAN {
			return fmt.Errorf("segment %q cannot use the <default> segment's port (ports.serf_lan = %d)", s.Name, s.Bind.Port)
		}
		if s.Bind.Port == rt.SerfPortWAN {
			// Provides a more user-friendly error message than would otherwise be provided
			return fmt.Errorf("segment %q cannot use the WAN port (ports.serf_wan = %d)", s.Name, s.Bind.Port)
		}
		if previous, ok := takenPorts[s.Bind.Port]; ok {
			// Print previous then current segment name to match order in user's configuration
			return fmt.Errorf("segments %q and %q cannot use the same port (%d)", previous, s.Name, s.Bind.Port)
		}
		takenPorts[s.Bind.Port] = s.Name

		if ipaddr.IsAny(s.Advertise) {
			return fmt.Errorf("segments[%s].advertise cannot be 0.0.0.0, :: or [::]", s.Name)
		}
	}

	return nil
}
