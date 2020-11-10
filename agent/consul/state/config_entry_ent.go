// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
)

// configTableSchema returns a new table schema used to store global
// config entries.
func configTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: configTableName,
		Indexes: map[string]*memdb.IndexSchema{
			"id": {
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Kind",
							Lowercase: true,
						},
						&memdb.StringFieldIndex{
							Field:     "Name",
							Lowercase: true,
						},
					},
				},
			},
			"kind": {
				Name:         "kind",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&memdb.StringFieldIndex{
							Field:     "Kind",
							Lowercase: true,
						},
						&namespaceIndex{},
					},
				},
			},
			"link": {
				Name:         "link",
				AllowMissing: true,
				Unique:       false,
				Indexer:      &ConfigEntryLinkIndex{},
			},
			"namespace": {
				Name:         "namespace",
				AllowMissing: false,
				Unique:       false,
				Indexer:      &namespaceIndex{},
			},
			"intention-legacy-id": {
				Name:         "intention-legacy-id",
				AllowMissing: true,
				Unique:       true,
				Indexer:      &ServiceIntentionLegacyIDIndex{},
			},
			"intention-source": {
				Name:         "intention-source",
				AllowMissing: true,
				Unique:       false,
				Indexer:      &ServiceIntentionSourceIndex{},
			},
		},
	}
}

func firstConfigEntryWithTxn(tx ReadTxn,
	kind, name string, entMeta *structs.EnterpriseMeta) (interface{}, error) {

	return tx.First(configTableName, "id", entMeta.NamespaceOrDefault(), kind, name)
}

func firstWatchConfigEntryWithTxn(tx ReadTxn,
	kind, name string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {

	return tx.FirstWatch(configTableName, "id", entMeta.NamespaceOrDefault(), kind, name)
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
		return tx.Get(configTableName, "id")
	}
	return tx.Get(configTableName, "namespace", entMeta.NamespaceOrDefault())
}

func getConfigEntryKindsWithTxn(tx ReadTxn,
	kind string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == structs.WildcardSpecifier {
		return tx.Get(configTableName, "kind_prefix", kind, "")
	}
	return tx.Get(configTableName, "kind", kind, ns)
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
