// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
)

type EnterpriseServiceUsage struct {
	// A map of namespace to number of unique services registered in that namespace
	NamespaceServices map[string]int

	// A map of namespace to number of service instances registered in that namespace
	NamespaceServiceInstances map[string]int
}

// addEnterpriseServiceUsage updates the usageDeltas map with any
// enterprise-specific information, mostly related to tracking service usage
// per namespace. instanceCount is used to identify whether or not a unique
// service was added or removed.
func addEnterpriseServiceUsage(usageDeltas map[string]int, change memdb.Change, serviceState uniqueServiceState) {
	// Safety check just in case, below this we rely on the fact that we can
	// cast interface{} to *structs.ServiceNode
	if change.Table != servicesTableName {
		return
	}

	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	svc := changeObject(change).(*structs.ServiceNode)
	usageDeltas[namespacedIndexEntryName(svc.NamespaceOrDefault(), servicesTableName)] += delta

	if serviceState == Deleted {
		usageDeltas[namespacedIndexEntryName(svc.NamespaceOrDefault(), serviceNamesUsageTable)] += -1
	} else if serviceState == Created {
		usageDeltas[namespacedIndexEntryName(svc.NamespaceOrDefault(), serviceNamesUsageTable)] += 1
	}

	return
}

func compileEnterpriseUsage(tx ReadTxn, usage ServiceUsage) (ServiceUsage, error) {
	namespaceInstances := make(map[string]int)
	namespaceServices := make(map[string]int)

	_, namespaces, err := namespaceListTxn(tx, nil)
	if err != nil {
		return ServiceUsage{}, err
	}

	for _, ns := range namespaces {
		namespaceInstanceUsage, err := firstUsageEntry(tx, namespacedIndexEntryName(ns.Name, servicesTableName))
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
