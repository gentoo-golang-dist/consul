// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
)

func addEnterpriseIndexTableConfigEntries(table *memdb.TableSchema) {
	addNamespaceIndex(table.Indexes[indexID])

	table.Indexes[indexNamespace] = &memdb.IndexSchema{
		Name:         indexNamespace,
		AllowMissing: false,
		Unique:       false,
		Indexer:      &namespaceIndex{},
	}

	// TODO: why is this the only place where the namespace index is appended and not prepended?
	table.Indexes[indexKind].Indexer = &memdb.CompoundIndex{
		Indexes: []memdb.Indexer{
			&memdb.StringFieldIndex{
				Field:     "Kind",
				Lowercase: true,
			},
			&namespaceIndex{},
		},
	}
}

func firstConfigEntryWithTxn(tx ReadTxn,
	kind, name string, entMeta *structs.EnterpriseMeta) (interface{}, error) {

	return tx.First(tableConfigEntries, "id", entMeta.NamespaceOrDefault(), kind, name)
}

func firstWatchConfigEntryWithTxn(tx ReadTxn,
	kind, name string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {

	return tx.FirstWatch(tableConfigEntries, "id", entMeta.NamespaceOrDefault(), kind, name)
}

func validateConfigEntryEnterprise(tx ReadTxn, conf structs.ConfigEntry) error {
	if conf == nil {
		return fmt.Errorf("cannot insert nil config entry")
	}

	ns := conf.GetEnterpriseMeta().NamespaceOrDefault()

	if ns == structs.WildcardSpecifier && conf.GetKind() == structs.ServiceIntentions {
		// The wildcard namespace is currently only permitted to be used for
		// service-intentions.
		return nil
	}

	if err := validateNamespaceExistence(tx, ns, false); err != nil {
		return fmt.Errorf("cannot insert config entry into invalid namespace: %v", err)
	}

	return nil
}

func getAllConfigEntriesWithTxn(tx ReadTxn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	if entMeta.NamespaceOrDefault() == "*" {
		return tx.Get(tableConfigEntries, "id")
	}
	return tx.Get(tableConfigEntries, "namespace", entMeta.NamespaceOrDefault())
}

func getConfigEntryKindsWithTxn(tx ReadTxn,
	kind string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == structs.WildcardSpecifier {
		return tx.Get(tableConfigEntries, "kind_prefix", kind, "")
	}
	return tx.Get(tableConfigEntries, "kind", kind, ns)
}

func configIntentionsConvertToList(iter memdb.ResultIterator, entMeta *structs.EnterpriseMeta) structs.Intentions {
	ns := entMeta.NamespaceOrDefault()
	nsWild := ns == structs.WildcardSpecifier

	var results structs.Intentions
	for v := iter.Next(); v != nil; v = iter.Next() {
		entry := v.(*structs.ServiceIntentionsConfigEntry)
		for _, src := range entry.Sources {
			ixn := entry.ToIntention(src)
			if nsWild || ixn.SourceNS == structs.WildcardSpecifier ||
				ixn.DestinationNS == structs.WildcardSpecifier ||
				ixn.SourceNS == ns ||
				ixn.DestinationNS == ns {
				results = append(results, ixn)
			}
		}
	}
	return results
}
