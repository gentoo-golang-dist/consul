//go:build consulent
// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func getIntentionPrecedenceMatchServiceNames(serviceName string, entMeta *acl.EnterpriseMeta) []structs.ServiceName {
	ns := entMeta.NamespaceOrDefault()

	if ns == structs.WildcardSpecifier { // double wildcard requested
		return []structs.ServiceName{
			structs.NewServiceName(structs.WildcardSpecifier, entMeta.WithWildcardNamespace()),
		}
	}

	if serviceName == structs.WildcardSpecifier {
		return []structs.ServiceName{
			structs.NewServiceName(structs.WildcardSpecifier, entMeta),
			structs.NewServiceName(structs.WildcardSpecifier, entMeta.WithWildcardNamespace()),
		}
	}

	return []structs.ServiceName{
		structs.NewServiceName(serviceName, entMeta),
		structs.NewServiceName(structs.WildcardSpecifier, entMeta),
		structs.NewServiceName(structs.WildcardSpecifier, entMeta.WithWildcardNamespace()),
	}
}

func readSourceSamenessIntentionsFromConfigEntriesForServiceTxn(
	tx ReadTxn,
	ws memdb.WatchSet,
	serviceName string,
	sourceEntMeta *acl.EnterpriseMeta,
	results structs.Intentions,
	targetType structs.IntentionTargetType,
) (structs.Intentions, error) {
	// Fetch all sameness group config entries that reference the given partition.
	iter, err := tx.Get(tableConfigEntries, indexSamenessGroupMember, sourceEntMeta.PartitionOrDefault())
	if err != nil {
		return nil, fmt.Errorf("failed config entry lookup: %s", err)
	}
	ws.Add(iter.WatchCh())

	var samenessGroups []*structs.SamenessGroupConfigEntry
	for v := iter.Next(); v != nil; v = iter.Next() {
		samenessGroups = append(samenessGroups, v.(*structs.SamenessGroupConfigEntry))
	}

	if len(samenessGroups) == 0 {
		return results, nil
	}

	// For each sameness group, find all intentions that reference the sameness groups (that we know have
	// the correct partition as a member) as a source and have the correct service name.
	for _, samenessGroup := range samenessGroups {
		em := acl.NewEnterpriseMetaWithPartition(samenessGroup.PartitionOrDefault(), sourceEntMeta.NamespaceOrDefault())
		sn := structs.NewServiceName(serviceName, &em)
		fullSn := structs.ServiceNameWithSamenessGroup{
			SamenessGroup: samenessGroup.Name,
			ServiceName:   sn,
		}

		iter, err := tx.Get(tableConfigEntries, indexSourceSamenessGroup, fullSn)
		if err != nil {
			return nil, fmt.Errorf("failed config entry lookup: %s", err)
		}
		ws.Add(iter.WatchCh())

		for v := iter.Next(); v != nil; v = iter.Next() {
			entry := v.(*structs.ServiceIntentionsConfigEntry)
			entMeta := entry.DestinationServiceName().EnterpriseMeta

			kind, err := serviceIntentionsToGatewayServiceKind(tx, entry.DestinationServiceName().Name, entMeta)
			if err != nil {
				return nil, err
			}

			for _, src := range entry.Sources {
				if src.SamenessGroup == samenessGroup.Name && src.Name == sn.Name && src.NamespaceOrDefault() == sn.NamespaceOrDefault() {
					canAdd, err := intentionMatches(targetType, kind, entry.HasWildcardDestination())
					if err != nil {
						return nil, err
					}

					if canAdd {
						results = append(results, entry.ToIntention(src))
					}
				}
			}
		}
	}

	return results, nil
}
