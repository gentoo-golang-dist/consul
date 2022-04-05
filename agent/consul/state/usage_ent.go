//go:build consulent
// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

type EnterpriseServiceUsage struct {
	// A map of partition+namespace to number of unique services registered in that namespace
	PartitionNamespaceServices map[string]map[string]int

	// A map of partition+namespace to number of service instances registered in that namespace
	PartitionNamespaceServiceInstances map[string]map[string]int

	// A map of partition+namespace+kind to number of service-mesh instances registered in that namespace
	PartitionNamespaceConnectServiceInstances map[string]map[string]map[string]int
}

type EnterpriseNodeUsage struct {
	PartitionNodes map[string]int
}

type EnterpriseKVUsage struct {
	// A map of namespace to number of KV entries in that namespace
	NamespaceKV map[string]int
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

func addEnterpriseKVUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	svc := changeObject(change).(*structs.DirEntry)
	usageDeltas[namespacedIndexEntryName(svc.EnterpriseMeta.Namespace, "kvs")] += delta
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
	_, partitions, err := partitionListTxn(tx, nil)
	if err != nil {
		return NodeUsage{}, err
	}

	partitionNodes := make(map[string]int)

	for _, partition := range partitions {
		nodes, err := firstUsageEntry(tx, partitionedIndexEntryName(tableNodes, partition.Name))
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
	_, partitions, err := partitionListTxn(tx, nil)
	if err != nil {
		return ServiceUsage{}, err
	}

	var (
		partitionInstances        = make(map[string]map[string]int)
		partitionServices         = make(map[string]map[string]int)
		partitionConnectInstances = make(map[string]map[string]map[string]int)
	)

	for _, partition := range partitions {
		namespaceInstances := make(map[string]int)
		namespaceServices := make(map[string]int)
		namespaceConnectKindInstances := make(map[string]map[string]int)

		_, namespaces, err := namespaceListTxn(tx, nil, partition.Name)
		if err != nil {
			return ServiceUsage{}, fmt.Errorf("failed to list namespaces in the %q partition: %w", partition.Name, err)
		}

		for _, ns := range namespaces {
			entMeta := acl.NewEnterpriseMetaWithPartition(partition.Name, ns.Name)

			namespaceInstanceUsage, err := firstUsageEntry(tx, partitionedAndNamespacedIndexEntryName(tableServices, &entMeta))
			if err != nil {
				return ServiceUsage{}, fmt.Errorf("failed partition %q namespace %q services lookup: %s", partition.Name, ns.Name, err)
			}

			namespaceNamesUsage, err := firstUsageEntry(tx, partitionedAndNamespacedIndexEntryName(serviceNamesUsageTable, &entMeta))
			if err != nil {
				return ServiceUsage{}, fmt.Errorf("failed partition %q namespace %q services lookup: %s", partition.Name, ns.Name, err)
			}

			serviceKindInstances := make(map[string]int)
			for _, kind := range allConnectKind {
				usage, err := firstUsageEntry(tx, partitionedAndNamespacedIndexEntryName(connectUsageTableName(kind), &entMeta))
				if err != nil {
					return ServiceUsage{}, fmt.Errorf("failed services lookup: %s", err)
				}
				serviceKindInstances[kind] = usage.Count
			}

			namespaceInstances[ns.Name] = namespaceInstanceUsage.Count
			namespaceServices[ns.Name] = namespaceNamesUsage.Count
			namespaceConnectKindInstances[ns.Name] = serviceKindInstances

		}

		partitionInstances[partition.Name] = namespaceInstances
		partitionServices[partition.Name] = namespaceServices
		partitionConnectInstances[partition.Name] = namespaceConnectKindInstances
	}

	usage.EnterpriseServiceUsage = EnterpriseServiceUsage{
		PartitionNamespaceServiceInstances:        partitionInstances,
		PartitionNamespaceServices:                partitionServices,
		PartitionNamespaceConnectServiceInstances: partitionConnectInstances,
	}
	return usage, nil
}

func compileEnterpriseKVUsage(tx ReadTxn, usage KVUsage) (KVUsage, error) {
	_, partitions, err := partitionListTxn(tx, nil)
	if err != nil {
		return KVUsage{}, err
	}

	// namespaces exist in a partition but aren't partition aware as far as the content
	// goes so we're only going to track the entries per namespace
	namespaceKV := make(map[string]int)

	for _, partition := range partitions {
		_, namespaces, err := namespaceListTxn(tx, nil, partition.Name)
		if err != nil {
			return KVUsage{}, fmt.Errorf("failed to list namespaces in the %q partition: %w", partition.Name, err)
		}

		for _, ns := range namespaces {
			if _, ok := namespaceKV[ns.Name]; ok {
				// we've already looked up this namespace so skip it
				continue
			}
			entMeta := acl.NewEnterpriseMetaWithPartition(partition.Name, ns.Name)

			namespaceKVUsage, err := firstUsageEntry(tx, namespacedIndexEntryName(entMeta.Namespace, "kvs"))
			if err != nil {
				return KVUsage{}, fmt.Errorf("failed namespace lookup %q in partition %q kvs lookup: %w", ns.Name, partition.Name, err)
			}

			namespaceKV[ns.Name] += namespaceKVUsage.Count
		}
	}

	usage.EnterpriseKVUsage = EnterpriseKVUsage{
		NamespaceKV: namespaceKV,
	}
	return usage, nil
}

func compileEnterpriseConfigEntryUsage(tx ReadTxn, usage ConfigEntryUsage) (ConfigEntryUsage, error) {
	_, partitions, err := partitionListTxn(tx, nil)
	if err != nil {
		return ConfigEntryUsage{}, err
	}

	var (
		partitionConfigByKind = make(map[string]map[string]map[string]int)
	)

	for _, partition := range partitions {

		namespaceConfigByKind := make(map[string]map[string]int)

		_, namespaces, err := namespaceListTxn(tx, nil, partition.Name)
		if err != nil {
			return ConfigEntryUsage{}, fmt.Errorf("failed to list namespaces in the %q partition: %w", partition.Name, err)
		}

		for _, ns := range namespaces {
			configByKind := make(map[string]int)
			entMeta := acl.NewEnterpriseMetaWithPartition(partition.Name, ns.Name)

			for _, kind := range structs.AllConfigEntryKinds {
				configEntryUsageTable := fmt.Sprintf("%s-%s", tableConfigEntries, kind)
				usage, err := firstUsageEntry(tx, partitionedAndNamespacedIndexEntryName(configEntryUsageTable, &entMeta))
				if err != nil {
					return ConfigEntryUsage{}, fmt.Errorf("failed services lookup: %s", err)
				}
				configByKind[kind] = usage.Count
			}

			namespaceConfigByKind[ns.Name] = configByKind
		}

		partitionConfigByKind[partition.Name] = namespaceConfigByKind
	}

	usage.EnterpriseConfigEntryUsage = EnterpriseConfigEntryUsage{
		PartitionNamespaceConfigByKind: partitionConfigByKind,
	}
	return usage, nil
}
