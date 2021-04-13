// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
)

type EnterpriseServiceUsage struct {
	// A map of namespace to number of unique services registered in that namespace
	NamespaceServices map[string]int

	// A map of namespace to number of service instances registered in that namespace
	NamespaceServiceInstances map[string]int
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
	usageDeltas[namespacedIndexEntryName(svc.NamespaceOrDefault(), tableServices)] += delta
}

// addEnterpriseServiceUsage updates the usageDeltas map with any
// enterprise-specific information, mostly related to tracking service usage
// per namespace.
func addEnterpriseServiceUsage(usageDeltas map[string]int, serviceStates map[structs.ServiceName]uniqueServiceState) {
	for svc, serviceState := range serviceStates {
		if serviceState == Deleted {
			usageDeltas[namespacedIndexEntryName(svc.NamespaceOrDefault(), serviceNamesUsageTable)] += -1
		} else if serviceState == Created {
			usageDeltas[namespacedIndexEntryName(svc.NamespaceOrDefault(), serviceNamesUsageTable)] += 1
		}
	}

	return
}

func compileEnterpriseUsage(tx ReadTxn, usage ServiceUsage) (ServiceUsage, error) {
	namespaceInstances := make(map[string]int)
	namespaceServices := make(map[string]int)

	// todo(partitions): Make this function partition-aware
	_, namespaces, err := namespaceListTxn(tx, nil, pbpartition.DefaultName)
	if err != nil {
		return ServiceUsage{}, err
	}

	for _, ns := range namespaces {
		namespaceInstanceUsage, err := firstUsageEntry(tx, namespacedIndexEntryName(ns.Name, tableServices))
		if err != nil {
			return ServiceUsage{}, fmt.Errorf("failed namespace %q services lookup: %s", ns.Name, err)
		}

		namespaceNamesUsage, err := firstUsageEntry(tx, namespacedIndexEntryName(ns.Name, serviceNamesUsageTable))
		if err != nil {
			return ServiceUsage{}, fmt.Errorf("failed namespace %q services lookup: %s", ns.Name, err)
		}

		namespaceInstances[ns.Name] = namespaceInstanceUsage.Count
		namespaceServices[ns.Name] = namespaceNamesUsage.Count
	}

	usage.EnterpriseServiceUsage = EnterpriseServiceUsage{
		NamespaceServiceInstances: namespaceInstances,
		NamespaceServices:         namespaceServices,
	}
	return usage, nil
}
