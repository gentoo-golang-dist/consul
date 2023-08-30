//go:build consulent
// +build consulent

package agent

import "github.com/armon/go-metrics"

func (s *HTTPHandlers) nodeMetricsLabels() []metrics.Label {
	return []metrics.Label{
		{Name: "node", Value: s.nodeName()},
		{Name: "partition", Value: s.nodePartition()},
	}
}

// nodePartition returns the node partition of the agent or default
func (s *HTTPHandlers) nodePartition() string {
	return s.agent.AgentEnterpriseMeta().PartitionOrDefault()
}
