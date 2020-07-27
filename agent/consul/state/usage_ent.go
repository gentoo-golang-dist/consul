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

func addEnterpriseUsage(usageDeltas map[string]int, change memdb.Change) {
	var delta int
	if change.Created() {
		delta = 1
	} else if change.Deleted() {
		delta = -1
	}

	switch change.Table {
	case "services":
		svc := changeObject(change).(*structs.ServiceNode)
		usageDeltas[namespacedIndexEntryName(svc.NamespaceOrDefault(), "services")] += delta
	}
}

// compileServiceUsage provides the logic for resolving OSS and Ent specific
// usage data. We need to split functions between OSS and Enterprise because we
// use the serviceIndexName function to range over id_prefix in the 'index'
// table, and that function computes different values between OSS and Ent.
func (s *Store) compileServiceUsage(tx *txn, totalInstances int) (ServiceUsage, error) {
	namespaceInstances := make(map[string]int)
	namespaceServices := make(map[string]int)

	_, namespaces, err := namespaceListTxn(tx, nil)
	if err != nil {
		return ServiceUsage{}, err
	}

	for _, ns := range namespaces {
		var serviceCount int
		results, err := tx.Get(
			"index",
			"id_prefix",
			serviceIndexName("", &structs.EnterpriseMeta{Namespace: ns.Name}),
		)
		if err != nil {
			return ServiceUsage{}, fmt.Errorf("failed namespaced services index lookup: %s", err)
		}
		for i := results.Next(); i != nil; i = results.Next() {
			serviceCount += 1
		}

		namespaceUsage, err := firstUsageEntry(tx, namespacedIndexEntryName(ns.Name, "services"))
		if err != nil {
			return ServiceUsage{}, fmt.Errorf("failed namespace %q services lookup: %s", ns.Name, err)
		}

		namespaceInstances[ns.Name] = namespaceUsage.Count
		namespaceServices[ns.Name] = serviceCount
	}

	var totalServices int
	for _, count := range namespaceServices {
		totalServices += count
	}

	return ServiceUsage{
		Services:         totalServices,
		ServiceInstances: totalInstances,
		EnterpriseServiceUsage: EnterpriseServiceUsage{
			NamespaceServices:         namespaceServices,
			NamespaceServiceInstances: namespaceInstances,
		},
	}, nil
}
