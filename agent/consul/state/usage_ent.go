//go:build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeering"
)

type EnterpriseNodeUsage struct {
	PartitionNodes map[string]int
}

type EnterprisePeeringUsage struct {
	// A map of partitions to number of peerings in the partition.
	PartitionPeerings map[string]int
}

type EnterpriseKVUsage struct {
	// A map[partition][namespace] to number of KV entries in that namespace
	PartitionNamespaceKV map[string]map[string]int
}

type EnterpriseConfigEntryUsage struct {
	// A map of partition+namespace+kind to number of config entries registered in that partition+namespace
	PartitionNamespaceConfigByKind map[string]map[string]map[string]int
}

func addEnterpriseNodeUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	svc := changeObject(change).(*structs.Node)
	usageDeltas[partitionedIndexEntryName(tableNodes, svc.PartitionOrDefault())] += delta
}

func addEnterprisePeeringUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	peering := changeObject(change).(*pbpeering.Peering)
	usageDeltas[partitionedIndexEntryName(tablePeering, peering.PartitionOrDefault())] += delta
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
	usageDeltas[partitionedAndNamespacedIndexEntryName(tableServices, &svc.EnterpriseMeta)] += delta
}

func addEnterpriseConnectServiceInstanceUsage(usageDeltas map[string]int, svc *structs.ServiceNode, delta int) {
	if svc.ServiceConnect.Native == true {
		tableName := connectUsageTableName(connectNativeInstancesTable)
		usageDeltas[partitionedAndNamespacedIndexEntryName(tableName, &svc.EnterpriseMeta)] += delta
	} else if svc.ServiceKind != structs.ServiceKindTypical {
		tableName := connectUsageTableName(string(svc.ServiceKind))
		usageDeltas[partitionedAndNamespacedIndexEntryName(tableName, &svc.EnterpriseMeta)] += delta
	}
}

// addEnterpriseServiceUsage updates the usageDeltas map with any
// enterprise-specific information, mostly related to tracking service usage
// per namespace.
func addEnterpriseServiceUsage(usageDeltas map[string]int, serviceStates map[structs.ServiceName]uniqueServiceState) {
	for svc, serviceState := range serviceStates {
		if serviceState == Deleted {
			usageDeltas[partitionedAndNamespacedIndexEntryName(serviceNamesUsageTable, &svc.EnterpriseMeta)] += -1
		} else if serviceState == Created {
			usageDeltas[partitionedAndNamespacedIndexEntryName(serviceNamesUsageTable, &svc.EnterpriseMeta)] += 1
		}
	}

	return
}

func addEnterpriseBillableServiceInstanceUsage(usageDeltas map[string]int, svc *structs.ServiceNode, delta int) {
	usageDeltas[partitionedAndNamespacedIndexEntryName(billableServiceInstancesTableName(), &svc.EnterpriseMeta)] += delta
}

func addEnterpriseKVUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	svc := changeObject(change).(*structs.DirEntry)
	usageDeltas[partitionedAndNamespacedIndexEntryName("kvs", &svc.EnterpriseMeta)] += delta
}

func addEnterpriseConfigEntryUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	entry := changeObject(change).(structs.ConfigEntry)
	configEntryUsageTable := fmt.Sprintf("%s-%s", tableConfigEntries, entry.GetKind())
	usageDeltas[partitionedAndNamespacedIndexEntryName(configEntryUsageTable, entry.GetEnterpriseMeta())] += delta
}

func compileEnterpriseNodeUsage(tx ReadTxn, usage NodeUsage) (NodeUsage, error) {
	partitionNames, err := listPartitionNamesIncludeDefault(nil, tx)
	if err != nil {
		return NodeUsage{}, err
	}

	partitionNodes := make(map[string]int)

	for _, partition := range partitionNames {
		nodes, err := firstUsageEntry(nil, tx, partitionedIndexEntryName(tableNodes, partition))
		if err != nil {
			return NodeUsage{}, fmt.Errorf("failed partition %q nodes lookup: %s", partition, err)
		}

		partitionNodes[partition] = nodes.Count
	}

	usage.EnterpriseNodeUsage = EnterpriseNodeUsage{
		PartitionNodes: partitionNodes,
	}
	return usage, nil
}

func compileEnterprisePeeringUsage(tx ReadTxn, usage PeeringUsage) (PeeringUsage, error) {
	partitionNames, err := listPartitionNamesIncludeDefault(nil, tx)
	if err != nil {
		return PeeringUsage{}, err
	}

	partitionPeerings := make(map[string]int)

	for _, partition := range partitionNames {
		peerings, err := firstUsageEntry(nil, tx, partitionedIndexEntryName(tablePeering, partition))
		if err != nil {
			return PeeringUsage{}, fmt.Errorf("failed partition %q peerings lookup: %s", partition, err)
		}

		partitionPeerings[partition] = peerings.Count
	}

	usage.EnterprisePeeringUsage = EnterprisePeeringUsage{
		PartitionPeerings: partitionPeerings,
	}
	return usage, nil
}

func compileEnterpriseServiceUsage(ws memdb.WatchSet, tx ReadTxn, usage structs.ServiceUsage) (structs.ServiceUsage, error) {
	partitionNames, err := listPartitionNamesIncludeDefault(ws, tx)
	if err != nil {
		return structs.ServiceUsage{}, err
	}

	var (
		partitionInstances         = make(map[string]map[string]int)
		partitionServices          = make(map[string]map[string]int)
		partitionConnectInstances  = make(map[string]map[string]map[string]int)
		partitionBillableInstances = make(map[string]map[string]int)
	)

	for _, partition := range partitionNames {
		namespaceInstances := make(map[string]int)
		namespaceServices := make(map[string]int)
		namespaceConnectKindInstances := make(map[string]map[string]int)
		namespaceBillableInstances := make(map[string]int)

		_, namespaces, err := namespaceListTxn(tx, ws, partition)
		if err != nil {
			return structs.ServiceUsage{}, fmt.Errorf("failed to list namespaces in the %q partition: %w", partition, err)
		}

		for _, ns := range namespaces {
			entMeta := acl.NewEnterpriseMetaWithPartition(partition, ns.Name)

			namespaceInstanceUsage, err := firstUsageEntry(nil, tx, partitionedAndNamespacedIndexEntryName(tableServices, &entMeta))
			if err != nil {
				return structs.ServiceUsage{}, fmt.Errorf("failed partition %q namespace %q services lookup: %s", partition, ns.Name, err)
			}

			namespaceNamesUsage, err := firstUsageEntry(nil, tx, partitionedAndNamespacedIndexEntryName(serviceNamesUsageTable, &entMeta))
			if err != nil {
				return structs.ServiceUsage{}, fmt.Errorf("failed partition %q namespace %q services lookup: %s", partition, ns.Name, err)
			}

			serviceKindInstances := make(map[string]int)
			for _, kind := range allConnectKind {
				usage, err := firstUsageEntry(ws, tx, partitionedAndNamespacedIndexEntryName(connectUsageTableName(kind), &entMeta))
				if err != nil {
					return structs.ServiceUsage{}, fmt.Errorf("failed services lookup: %s", err)
				}
				serviceKindInstances[kind] = usage.Count
			}

			namespaceBillableInstanceUsage, err := firstUsageEntry(nil, tx, partitionedAndNamespacedIndexEntryName(billableServiceInstancesTableName(), &entMeta))
			if err != nil {
				return structs.ServiceUsage{}, fmt.Errorf("failed partition %q namespace %q services lookup: %s", partition, ns.Name, err)
			}

			namespaceInstances[ns.Name] = namespaceInstanceUsage.Count
			namespaceServices[ns.Name] = namespaceNamesUsage.Count
			namespaceConnectKindInstances[ns.Name] = serviceKindInstances
			namespaceBillableInstances[ns.Name] = namespaceBillableInstanceUsage.Count
		}

		partitionInstances[partition] = namespaceInstances
		partitionServices[partition] = namespaceServices
		partitionConnectInstances[partition] = namespaceConnectKindInstances
		partitionBillableInstances[partition] = namespaceBillableInstances
	}

	usage.EnterpriseServiceUsage = structs.EnterpriseServiceUsage{
		PartitionNamespaceServiceInstances:         partitionInstances,
		PartitionNamespaceServices:                 partitionServices,
		PartitionNamespaceConnectServiceInstances:  partitionConnectInstances,
		PartitionNamespaceBillableServiceInstances: partitionBillableInstances,
	}
	return usage, nil
}

func compileEnterpriseKVUsage(tx ReadTxn, usage KVUsage) (KVUsage, error) {
	partitionNames, err := listPartitionNamesIncludeDefault(nil, tx)
	if err != nil {
		return KVUsage{}, err
	}

	// namespaces exist in a partition but aren't partition aware as far as the content
	// goes so we're only going to track the entries per namespace
	partitionNamespaceKV := make(map[string]map[string]int)

	for _, partition := range partitionNames {

		partitionNamespaceKV[partition] = make(map[string]int)

		_, namespaces, err := namespaceListTxn(tx, nil, partition)
		if err != nil {
			return KVUsage{}, fmt.Errorf("failed to list namespaces in the %q partition: %w", partition, err)
		}

		for _, ns := range namespaces {
			if _, ok := partitionNamespaceKV[partition][ns.Name]; ok {
				// we've already looked up this namespace so skip it
				continue
			}
			entMeta := acl.NewEnterpriseMetaWithPartition(partition, ns.Name)

			namespaceKVUsage, err := firstUsageEntry(nil, tx, partitionedAndNamespacedIndexEntryName("kvs", &entMeta))
			if err != nil {
				return KVUsage{}, fmt.Errorf("failed namespace lookup %q in partition %q kvs lookup: %w", ns.Name, partition, err)
			}

			partitionNamespaceKV[partition][ns.Name] += namespaceKVUsage.Count
		}
	}

	usage.EnterpriseKVUsage = EnterpriseKVUsage{
		PartitionNamespaceKV: partitionNamespaceKV,
	}
	return usage, nil
}

func compileEnterpriseConfigEntryUsage(tx ReadTxn, usage ConfigEntryUsage) (ConfigEntryUsage, error) {
	partitionNames, err := listPartitionNamesIncludeDefault(nil, tx)
	if err != nil {
		return ConfigEntryUsage{}, err
	}

	var (
		partitionConfigByKind = make(map[string]map[string]map[string]int)
	)

	for _, partition := range partitionNames {

		namespaceConfigByKind := make(map[string]map[string]int)

		_, namespaces, err := namespaceListTxn(tx, nil, partition)
		if err != nil {
			return ConfigEntryUsage{}, fmt.Errorf("failed to list namespaces in the %q partition: %w", partition, err)
		}

		for _, ns := range namespaces {
			configByKind := make(map[string]int)
			entMeta := acl.NewEnterpriseMetaWithPartition(partition, ns.Name)

			for _, kind := range structs.AllConfigEntryKinds {
				configEntryUsageTable := fmt.Sprintf("%s-%s", tableConfigEntries, kind)
				usage, err := firstUsageEntry(nil, tx, partitionedAndNamespacedIndexEntryName(configEntryUsageTable, &entMeta))
				if err != nil {
					return ConfigEntryUsage{}, fmt.Errorf("failed services lookup: %s", err)
				}
				configByKind[kind] = usage.Count
			}

			namespaceConfigByKind[ns.Name] = configByKind
		}

		partitionConfigByKind[partition] = namespaceConfigByKind
	}

	usage.EnterpriseConfigEntryUsage = EnterpriseConfigEntryUsage{
		PartitionNamespaceConfigByKind: partitionConfigByKind,
	}
	return usage, nil
}

func listPartitionNamesIncludeDefault(ws memdb.WatchSet, tx ReadTxn) ([]string, error) {
	_, partitions, err := partitionListTxn(tx, ws)
	if err != nil {
		return nil, err
	}

	if len(partitions) > 0 {
		partitionNames := make([]string, 0, len(partitions))
		for _, partition := range partitions {
			partitionNames = append(partitionNames, partition.Name)
		}
		return partitionNames, nil
	}

	// This will happen when running mixed >=1.11+ and <1.11 servers.
	// see: https://github.com/hashicorp/consul-enterprise/issues/1728
	return []string{pbpartition.DefaultName}, nil
}
