// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
)

type EnterpriseServiceUsage struct {
	// A map of partition+namespace to number of unique services registered in that namespace
	PartitionNamespaceServices map[string]map[string]int

	// A map of partition+namespace to number of service instances registered in that namespace
	PartitionNamespaceServiceInstances map[string]map[string]int
}

type EnterpriseNodeUsage struct {
	PartitionNodes map[string]int
}

func addEnterpriseNodeUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	svc := changeObject(change).(*structs.Node)
	usageDeltas[partitionedIndexEntryName(svc.PartitionOrDefault(), tableNodes)] += delta
}

// addEnterpriseServiceInstanceUsage updates the usageDeltas for
// enterprise-specific service instance changes.
func addEnterpriseServiceInstanceUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	svc := changeObject(change).(*structs.ServiceNode)
	usageDeltas[partitionedAndNamespacedIndexEntryName(&svc.EnterpriseMeta, tableServices)] += delta
}

// addEnterpriseServiceUsage updates the usageDeltas map with any
// enterprise-specific information, mostly related to tracking service usage
// per namespace.
func addEnterpriseServiceUsage(usageDeltas map[string]int, serviceStates map[structs.ServiceName]uniqueServiceState) {
	for svc, serviceState := range serviceStates {
		if serviceState == Deleted {
			usageDeltas[partitionedAndNamespacedIndexEntryName(&svc.EnterpriseMeta, serviceNamesUsageTable)] += -1
		} else if serviceState == Created {
			usageDeltas[partitionedAndNamespacedIndexEntryName(&svc.EnterpriseMeta, serviceNamesUsageTable)] += 1
		}
	}

	return
}

func compileEnterpriseNodeUsage(tx ReadTxn, usage NodeUsage) (NodeUsage, error) {
	_, partitions, err := partitionListTxn(tx)
	if err != nil {
		return NodeUsage{}, err
	}

	partitionNodes := make(map[string]int)

	for _, partition := range partitions {
		nodes, err := firstUsageEntry(tx, partitionedIndexEntryName(partition.Name, tableNodes))
		if err != nil {
			return NodeUsage{}, fmt.Errorf("failed partition %q nodes lookup: %s", partition.Name, err)
		}

		partitionNodes[partition.Name] = nodes.Count
	}

	usage.EnterpriseNodeUsage = EnterpriseNodeUsage{
		PartitionNodes: partitionNodes,
	}
	return usage, nil
}

func compileEnterpriseServiceUsage(tx ReadTxn, usage ServiceUsage) (ServiceUsage, error) {
	_, partitions, err := partitionListTxn(tx)
	if err != nil {
		return ServiceUsage{}, err
	}

	var (
		partitionInstances = make(map[string]map[string]int)
		partitionServices  = make(map[string]map[string]int)
	)

	for _, partition := range partitions {
		namespaceInstances := make(map[string]int)
		namespaceServices := make(map[string]int)

		_, namespaces, err := namespaceListTxn(tx, nil, partition.Name)
		if err != nil {
			return ServiceUsage{}, fmt.Errorf("failed to list namespaces in the %q partition: %w", partition.Name, err)
		}

		for _, ns := range namespaces {
			entMeta := structs.NewEnterpriseMetaWithPartition(partition.Name, ns.Name)

			namespaceInstanceUsage, err := firstUsageEntry(tx, partitionedAndNamespacedIndexEntryName(&entMeta, tableServices))
			if err != nil {
				return ServiceUsage{}, fmt.Errorf("failed partition %q namespace %q services lookup: %s", partition.Name, ns.Name, err)
			}

			namespaceNamesUsage, err := firstUsageEntry(tx, partitionedAndNamespacedIndexEntryName(&entMeta, serviceNamesUsageTable))
			if err != nil {
				return ServiceUsage{}, fmt.Errorf("failed partition %q namespace %q services lookup: %s", partition.Name, ns.Name, err)
			}

			namespaceInstances[ns.Name] = namespaceInstanceUsage.Count
			namespaceServices[ns.Name] = namespaceNamesUsage.Count
		}

		partitionInstances[partition.Name] = namespaceInstances
		partitionServices[partition.Name] = namespaceServices
	}

	usage.EnterpriseServiceUsage = EnterpriseServiceUsage{
		PartitionNamespaceServiceInstances: partitionInstances,
		PartitionNamespaceServices:         partitionServices,
	}
	return usage, nil
}
