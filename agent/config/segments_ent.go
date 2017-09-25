// +build ent

package config

import (
	"fmt"

	"github.com/hashicorp/consul/ipaddr"
)

func (b *Builder) validateSegments(rt RuntimeConfig) error {
	if rt.ServerMode && rt.SegmentName != "" {
		return fmt.Errorf("Segment name can only be set on agents (server = false)")
	}
	if !rt.ServerMode && len(rt.Segments) > 0 {
		return fmt.Errorf("Segments can only be configured on servers (server = true)")
	}
	if rt.ServerMode && len(rt.Segments) > rt.SegmentLimit {
		return fmt.Errorf("cannot configure more than %d segments", rt.SegmentLimit)
	}
	for _, s := range rt.Segments {
		if len(s.Name) > rt.SegmentNameLimit {
			return fmt.Errorf("segment[%s].name is too long. Please use %d characters or less", s.Name, rt.SegmentNameLimit)
		}
		if s.Bind != nil && s.Bind.Port <= 0 {
			return fmt.Errorf("segment[%s].port must be >0", s.Name)
		}
		if ipaddr.IsAny(s.Advertise) {
			return fmt.Errorf("segments[%s].advertise cannot be 0.0.0.0, :: or [::]", s.Name)
		}
	}
	return nil
}
