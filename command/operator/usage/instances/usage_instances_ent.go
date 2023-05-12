//go:build consulent
// +build consulent

package instances

import "github.com/hashicorp/consul/api"

const showPartitionNamespace = true

func getBillableInstanceCounts(usage api.ServiceUsage, datacenter string) []serviceCount {
	var counts []serviceCount

	for part, namespaces := range usage.PartitionNamespaceBillableServiceInstances {
		for ns, instanceCount := range namespaces {
			var svcCount int
			if partitionServices, ok := usage.PartitionNamespaceServices[part]; ok && partitionServices != nil {
				svcCount = partitionServices[ns]
			}
			counts = append(counts, serviceCount{
				datacenter:    datacenter,
				partition:     part,
				namespace:     ns,
				instanceCount: instanceCount,
				services:      svcCount,
			})
		}
	}

	return counts
}

func getConnectInstanceCounts(usage api.ServiceUsage, datacenter string) []serviceCount {
	var counts []serviceCount

	for part, namespaces := range usage.PartitionNamespaceConnectServiceInstances {
		for ns, serviceCounts := range namespaces {
			for serviceType, instanceCount := range serviceCounts {
				counts = append(counts, serviceCount{
					datacenter:    datacenter,
					partition:     part,
					namespace:     ns,
					serviceType:   serviceType,
					instanceCount: instanceCount,
				})
			}
		}
	}

	return counts
}
