// +build consulent

package state

import (
	"fmt"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
)

func indexFromConfigEntryKindName(arg interface{}) ([]byte, error) {
	switch n := arg.(type) {
	case *structs.EnterpriseMeta:
		var b indexBuilder
		b.String(n.NamespaceOrDefault())
		return b.Bytes(), nil
	case structs.EnterpriseMeta:
		var b indexBuilder
		b.String(n.NamespaceOrDefault())
		return b.Bytes(), nil
	case ConfigEntryKindQuery:
		var b indexBuilder
		b.String(n.NamespaceOrDefault())
		b.String(strings.ToLower(n.Kind))
		return b.Bytes(), nil
	case ConfigEntryKindName:
		var b indexBuilder
		b.String(n.NamespaceOrDefault())
		b.String(strings.ToLower(n.Kind))
		b.String(strings.ToLower(n.Name))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("invalid type for ConfigEntryKindName query: %T", arg)
}

func indexFromConfigEntry(raw interface{}) ([]byte, error) {
	c, ok := raw.(structs.ConfigEntry)
	if !ok {
		return nil, fmt.Errorf("type must be structs.ConfigEntry: %T", raw)
	}

	if c.GetName() == "" || c.GetKind() == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(c.GetEnterpriseMeta().NamespaceOrDefault())
	b.String(strings.ToLower(c.GetKind()))
	b.String(strings.ToLower(c.GetName()))
	return b.Bytes(), nil
}

// indexKindFromConfigEntry indexes kinds without a namespace for any config
// entries that span all namespaces.
func indexKindFromConfigEntry(raw interface{}) ([]byte, error) {
	c, ok := raw.(structs.ConfigEntry)
	if !ok {
		return nil, fmt.Errorf("type must be structs.ConfigEntry: %T", raw)
	}

	if c.GetKind() == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	// TODO(domains):
	b.String(strings.ToLower(c.GetKind()))
	return b.Bytes(), nil
}

func indexFromConfigEntryKindQuery(raw interface{}) ([]byte, error) {
	q, ok := raw.(ConfigEntryKindQuery)
	if !ok {
		return nil, fmt.Errorf("type must be structs.ConfigEntry: %T", raw)
	}

	var b indexBuilder
	// TODO(domains):
	b.String(strings.ToLower(q.Kind))
	return b.Bytes(), nil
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
