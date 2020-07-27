// +build consulent

package usagemetrics

import (
	"github.com/armon/go-metrics"
	"github.com/hashicorp/consul/agent/consul/state"
)

func (u *UsageMetricsReporter) emitEnterpriseUsage(serviceUsage state.ServiceUsage) {
	for ns, serviceCount := range serviceUsage.NamespaceServices {
		metrics.SetGaugeWithLabels(
			[]string{"consul", "state", "services"},
			float32(serviceCount),
			append(u.metricLabels, metrics.Label{Name: "namespace", Value: ns}),
		)
	}

	for ns, serviceInstanceCount := range serviceUsage.NamespaceServiceInstances {
		metrics.SetGaugeWithLabels(
			[]string{"consul", "state", "service_instances"},
			float32(serviceInstanceCount),
			append(u.metricLabels, metrics.Label{Name: "namespace", Value: ns}),
		)
	}
}
