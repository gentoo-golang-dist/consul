//go:build consulent

package usagemetrics

import (
	"github.com/armon/go-metrics"
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/structs"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
)

func (u *UsageMetricsReporter) emitNodeUsage(nodeUsage state.NodeUsage) {
	// HCS does not bill on this metric
	for partition, nodeCount := range nodeUsage.PartitionNodes {
		metrics.SetGaugeWithLabels(
			[]string{"consul", "state", "nodes"},
			float32(nodeCount),
			append(u.metricLabels,
				metrics.Label{Name: "partition", Value: partition},
			),
		)
		metrics.SetGaugeWithLabels(
			[]string{"state", "nodes"},
			float32(nodeCount),
			append(u.metricLabels,
				metrics.Label{Name: "partition", Value: partition},
			),
		)
	}
}

func (u *UsageMetricsReporter) emitPeeringUsage(peeringUsage state.PeeringUsage) {
	for partition, peeringCount := range peeringUsage.PartitionPeerings {
		metrics.SetGaugeWithLabels(
			[]string{"consul", "state", "peerings"},
			float32(peeringCount),
			append(u.metricLabels,
				metrics.Label{Name: "partition", Value: partition},
			),
		)
		metrics.SetGaugeWithLabels(
			[]string{"state", "peerings"},
			float32(peeringCount),
			append(u.metricLabels,
				metrics.Label{Name: "partition", Value: partition},
			),
		)
	}
}

func (u *UsageMetricsReporter) emitMemberUsage(members []serf.Member) {
	type partAndSeg struct {
		partition string
		segment   string
	}

	var (
		servers      = 0
		clients      = make(map[partAndSeg]int)
		totalClients = 0
	)

	for _, m := range members {
		switch m.Tags["role"] {
		case "node":
			partition := acl.PartitionOrDefault(m.Tags["ap"])
			clients[partAndSeg{partition: partition, segment: m.Tags["segment"]}]++
			totalClients++
		case "consul":
			servers++
		}
	}

	for key, c := range clients {
		// HCS does not bill on this metric since it contains a segment label
		metrics.SetGaugeWithLabels(
			[]string{"consul", "members", "clients"},
			float32(c),
			append(u.metricLabels,
				metrics.Label{Name: "partition", Value: key.partition},
				metrics.Label{Name: "segment", Value: key.segment},
			),
		)
		metrics.SetGaugeWithLabels(
			[]string{"members", "clients"},
			float32(c),
			append(u.metricLabels,
				metrics.Label{Name: "partition", Value: key.partition},
				metrics.Label{Name: "segment", Value: key.segment},
			),
		)
	}

	// HCS bills based on a segment-less consul_members_clients query
	metrics.SetGaugeWithLabels(
		[]string{"consul", "members", "clients"},
		float32(totalClients),
		u.metricLabels,
	)
	metrics.SetGaugeWithLabels(
		[]string{"members", "clients"},
		float32(totalClients),
		u.metricLabels,
	)

	// HCS does not bill on this metric
	metrics.SetGaugeWithLabels(
		[]string{"consul", "members", "servers"},
		float32(servers),
		u.metricLabels,
	)
	metrics.SetGaugeWithLabels(
		[]string{"members", "servers"},
		float32(servers),
		u.metricLabels,
	)
}

func (u *UsageMetricsReporter) emitServiceUsage(serviceUsage structs.ServiceUsage) {
	// HCS does not bill on this metric
	for partition, namespaceServices := range serviceUsage.PartitionNamespaceServices {
		for ns, serviceCount := range namespaceServices {
			metrics.SetGaugeWithLabels(
				[]string{"consul", "state", "services"},
				float32(serviceCount),
				append(u.metricLabels,
					metrics.Label{Name: "partition", Value: partition},
					metrics.Label{Name: "namespace", Value: ns},
				),
			)
			metrics.SetGaugeWithLabels(
				[]string{"state", "services"},
				float32(serviceCount),
				append(u.metricLabels,
					metrics.Label{Name: "partition", Value: partition},
					metrics.Label{Name: "namespace", Value: ns},
				),
			)
		}
	}

	// HCS bills based on a all consul_state_service_instances summed together
	for partition, namespaceServiceInstances := range serviceUsage.PartitionNamespaceServiceInstances {
		for ns, serviceInstanceCount := range namespaceServiceInstances {
			metrics.SetGaugeWithLabels(
				[]string{"consul", "state", "service_instances"},
				float32(serviceInstanceCount),
				append(u.metricLabels,
					metrics.Label{Name: "partition", Value: partition},
					metrics.Label{Name: "namespace", Value: ns},
				),
			)
			metrics.SetGaugeWithLabels(
				[]string{"state", "service_instances"},
				float32(serviceInstanceCount),
				append(u.metricLabels,
					metrics.Label{Name: "partition", Value: partition},
					metrics.Label{Name: "namespace", Value: ns},
				),
			)
		}
	}

	for partition, namespaceConnectServiceInstances := range serviceUsage.PartitionNamespaceConnectServiceInstances {
		for ns, connectServiceKindInstances := range namespaceConnectServiceInstances {
			for kind, connectServiceCount := range connectServiceKindInstances {
				metrics.SetGaugeWithLabels(
					[]string{"consul", "state", "connect_instances"},
					float32(connectServiceCount),
					append(u.metricLabels,
						metrics.Label{Name: "partition", Value: partition},
						metrics.Label{Name: "namespace", Value: ns},
						metrics.Label{Name: "kind", Value: kind},
					),
				)
				metrics.SetGaugeWithLabels(
					[]string{"state", "connect_instances"},
					float32(connectServiceCount),
					append(u.metricLabels,
						metrics.Label{Name: "partition", Value: partition},
						metrics.Label{Name: "namespace", Value: ns},
						metrics.Label{Name: "kind", Value: kind},
					),
				)
			}
		}
	}

	metrics.SetGaugeWithLabels(
		[]string{"state", "billable_service_instances"},
		float32(serviceUsage.BillableServiceInstances),
		u.metricLabels,
	)
}

func (u *UsageMetricsReporter) emitKVUsage(kvUsage state.KVUsage) {
	for partition, nameSpaceKVCount := range kvUsage.PartitionNamespaceKV {
		for ns, kvCount := range nameSpaceKVCount {
			metrics.SetGaugeWithLabels(
				[]string{"consul", "state", "kv_entries"},
				float32(kvCount),
				append(u.metricLabels,
					metrics.Label{Name: "partition", Value: partition},
					metrics.Label{Name: "namespace", Value: ns},
				),
			)
			metrics.SetGaugeWithLabels(
				[]string{"state", "kv_entries"},
				float32(kvCount),
				append(u.metricLabels,
					metrics.Label{Name: "partition", Value: partition},
					metrics.Label{Name: "namespace", Value: ns},
				),
			)
		}
	}
}

func (u *UsageMetricsReporter) emitConfigEntryUsage(configUsage state.ConfigEntryUsage) {
	for partition, namespaceConfigByKind := range configUsage.PartitionNamespaceConfigByKind {
		for ns, configByKind := range namespaceConfigByKind {
			for kind, i := range configByKind {
				metrics.SetGaugeWithLabels(
					[]string{"consul", "state", "config_entries"},
					float32(i),
					append(u.metricLabels,
						metrics.Label{Name: "partition", Value: partition},
						metrics.Label{Name: "namespace", Value: ns},
						metrics.Label{Name: "kind", Value: kind},
					),
				)
				metrics.SetGaugeWithLabels(
					[]string{"state", "config_entries"},
					float32(i),
					append(u.metricLabels,
						metrics.Label{Name: "partition", Value: partition},
						metrics.Label{Name: "namespace", Value: ns},
						metrics.Label{Name: "kind", Value: kind},
					),
				)
			}
		}
	}
}
