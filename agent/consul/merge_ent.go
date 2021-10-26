//go:build consulent
// +build consulent

package consul

import (
	"fmt"

	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/structs"
)

func (md *lanMergeDelegate) enterpriseNotifyMergeMember(m *serf.Member) error {
	memberPartition := m.Tags["ap"]

	memberIsServer, _ := metadata.IsConsulServer(*m)
	if memberIsServer && !structs.IsDefaultPartition(memberPartition) {
		return fmt.Errorf("Server member '%s' part of wrong partition '%s'", m.Name, memberPartition)
	}

	if md.server {
		// This node is a server so it doesn't care what partition it sees.
	} else {
		// This node is a client, so it only cares about nodes in its
		// current partition and the servers in the default partition.
		switch {
		case structs.EqualPartitions(md.partition, memberPartition):
		case memberIsServer:
		default:
			return fmt.Errorf("Member '%s' part of wrong partition '%s'", m.Name, memberPartition)
		}
	}

	if m.Tags["segment"] != "" && !structs.IsDefaultPartition(memberPartition) {
		return fmt.Errorf("Member '%s' cannot be part of both a segment '%s' and a partition '%s'", m.Name, m.Tags["segment"], memberPartition)
	}

	if segment := m.Tags["segment"]; segment != md.segment {
		// Format segment names for printing:
		// - Empty segment -> <default>
		// - Non-empty     -> wrap in ''
		var segmentFormatted string
		var mdSegmentFormatted string

		if segment == "" {
			segmentFormatted = `<default>`
		} else {
			segmentFormatted = `'` + segment + `'`
		}

		if md.segment == "" {
			mdSegmentFormatted = `<default>`
		} else {
			mdSegmentFormatted = `'` + md.segment + `'`
		}

		if memberIsServer {
			// This really is only possible if you join two clients in
			// different segments and they push/pull a server between them.
			return fmt.Errorf("Server member '%s' part of wrong segment %s, there must be a bad cross-segment client join happening", m.Name, segmentFormatted)
		}

		return fmt.Errorf("Member '%s' part of wrong segment %s, must be on same segment (%s) as member '%s'",
			m.Name, segmentFormatted, mdSegmentFormatted, md.nodeName)
	}

	return nil
}
