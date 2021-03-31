// +build consulent

package state

import (
	"fmt"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func addEnterpriseIndexTableConfigEntries(schema *memdb.TableSchema) {
	schema.Indexes[indexID].Indexer = indexerSingleWithPrefix{
		readIndex:   indexFromConfigEntryKindName,
		writeIndex:  indexWithEnterpriseIndexable(indexFromConfigEntry),
		prefixIndex: indexFromConfigEntryKindName,
	}

	// TODO(partitions): prefix indexKind
}

func indexFromConfigEntryKindName(arg interface{}) ([]byte, error) {
	switch n := arg.(type) {
	case *structs.EnterpriseMeta:
		var b indexBuilder
		b.String(n.PartitionOrDefault())
		b.String(n.NamespaceOrDefault())
		return b.Bytes(), nil
	case structs.EnterpriseMeta:
		var b indexBuilder
		b.String(n.PartitionOrDefault())
		b.String(n.NamespaceOrDefault())
		return b.Bytes(), nil
	case ConfigEntryKindQuery:
		var b indexBuilder
		b.String(n.PartitionOrDefault())

		ns := n.NamespaceOrDefault()
		if n.Kind == structs.ProxyDefaults {
			ns = pbnamespace.DefaultName
		}
		b.String(ns)
		b.String(strings.ToLower(n.Kind))
		return b.Bytes(), nil
	case ConfigEntryKindName:
		var b indexBuilder
		b.String(n.PartitionOrDefault())

		ns := n.NamespaceOrDefault()
		if n.Kind == structs.ProxyDefaults {
			ns = pbnamespace.DefaultName
		}
		b.String(ns)
		b.String(strings.ToLower(n.Kind))
		b.String(strings.ToLower(n.Name))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("invalid type for ConfigEntryKindName query: %T", arg)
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
		return tx.Get(tableConfigEntries, indexID)
	}
	return tx.Get(tableConfigEntries, indexID+"_prefix", entMeta)
}

func getConfigEntryKindsWithTxn(
	tx ReadTxn,
	kind string,
	entMeta *structs.EnterpriseMeta,
) (memdb.ResultIterator, error) {
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMeta()
	}
	q := ConfigEntryKindQuery{Kind: kind, EnterpriseMeta: *entMeta}

	ns := entMeta.NamespaceOrDefault()
	if ns == structs.WildcardSpecifier {
		return tx.Get(tableConfigEntries, indexKind, q)
	}
	return tx.Get(tableConfigEntries, indexID+"_prefix", q)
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

// Normalize the EnterpriseMeta fields. This method is required so that
// ConfigEntryKindName can be used as a key in a map.
func (c *ConfigEntryKindName) Normalize() {
	c.EnterpriseMeta.Normalize()
	if c.Kind == structs.ProxyDefaults {
		c.EnterpriseMeta.Namespace = pbnamespace.DefaultName
	}
}
