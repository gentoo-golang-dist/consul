//go:build consulent
// +build consulent

package state

import (
	"fmt"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func indexFromConfigEntryKindOnly(raw interface{}) ([]byte, error) {
	switch x := raw.(type) {
	case structs.ConfigEntry:
		if x.GetKind() == "" {
			return nil, errMissingValueForIndex
		}

		var b indexBuilder
		b.String(strings.ToLower(x.GetKind()))
		return b.Bytes(), nil
	case string:
		if x == "" {
			return nil, errMissingValueForIndex
		}
		var b indexBuilder
		b.String(strings.ToLower(x))
		return b.Bytes(), nil
	default:
		return nil, fmt.Errorf("type must be structs.ConfigEntry or string: %T", raw)
	}
}

func addEnterpriseIndexTableConfigEntries(schema *memdb.TableSchema) {
	schema.Indexes[indexID].Indexer = indexerSingleWithPrefix{
		readIndex:   indexFromConfigEntryKindName,
		writeIndex:  indexFromConfigEntryEnterprise,
		prefixIndex: indexFromConfigEntryKindName,
	}

	schema.Indexes[indexKind] = &memdb.IndexSchema{
		Name:         indexKind,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerMulti{
			readIndex:       indexFromConfigEntryKindQueryEnterprise,
			writeIndexMulti: indexWithWildcardNamespace(indexKindFromConfigEntry),
		},
	}
	schema.Indexes[indexKindOnly] = &memdb.IndexSchema{
		Name:         indexKindOnly,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerSingle{
			readIndex:  indexFromConfigEntryKindOnly,
			writeIndex: indexFromConfigEntryKindOnly,
		},
	}
}

func indexFromConfigEntryKindName(arg interface{}) ([]byte, error) {
	var b indexBuilder

	switch n := arg.(type) {
	case string:
		if n == "" {
			n = pbpartition.DefaultName
		}
		b.String(strings.ToLower(n))
		return b.Bytes(), nil
	case *acl.EnterpriseMeta:
		b.String(n.PartitionOrDefault())
		b.String(n.NamespaceOrDefault())
		return b.Bytes(), nil
	case acl.EnterpriseMeta:
		b.String(n.PartitionOrDefault())
		b.String(n.NamespaceOrDefault())
		return b.Bytes(), nil
	case ConfigEntryKindQuery:
		b.String(n.PartitionOrDefault())

		ns := n.NamespaceOrDefault()
		if n.Kind == structs.ProxyDefaults {
			ns = pbnamespace.DefaultName
		}
		b.String(ns)
		b.String(strings.ToLower(n.Kind))
		return b.Bytes(), nil
	case configentry.KindName:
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

	return nil, fmt.Errorf("invalid type for configentry.KindName query: %T", arg)
}

// indexFromConfigEntryEnterprise is an enterprise version of
// indexFromConfigEntry which adds special handling for the
// ProxyDefaults config entry, it can only exist in the default namespace.
func indexFromConfigEntryEnterprise(raw interface{}) ([]byte, error) {
	c, ok := raw.(structs.ConfigEntry)
	if !ok {
		return nil, fmt.Errorf("type must be structs.ConfigEntry: %T", raw)
	}

	if c.GetName() == "" || c.GetKind() == "" {
		return nil, errMissingValueForIndex
	}

	ei, ok := c.(enterpriseIndexable)
	if !ok {
		return nil, fmt.Errorf("type must be enterpriseIndexable: %T", raw)
	}

	if (c.GetKind() == structs.ProxyDefaults ||
		c.GetKind() == structs.ExportedServices ||
		c.GetKind() == structs.MeshConfig) &&
		ei.NamespaceOrDefault() != pbnamespace.DefaultName {
		return nil, fmt.Errorf("%q must be in the default namespace", c.GetKind())
	}

	var b indexBuilder
	b.String(ei.PartitionOrDefault())
	b.String(ei.NamespaceOrDefault())
	b.String(strings.ToLower(c.GetKind()))
	b.String(strings.ToLower(c.GetName()))
	return b.Bytes(), nil
}

// indexFromConfigEntryKindQueryEnterprise is an enterprise version of
// indexFromConfigEntryKindQuery which adds special handling for the
// ProxyDefaults config entry, it can only exist in the default namespace.
func indexFromConfigEntryKindQueryEnterprise(raw interface{}) ([]byte, error) {
	q, ok := raw.(ConfigEntryKindQuery)
	if !ok {
		return nil, fmt.Errorf("type must be ConfigEntryKindQuery: %T", raw)
	}

	var b indexBuilder
	b.String(q.PartitionOrDefault())
	ns := q.NamespaceOrDefault()
	if q.Kind == structs.ProxyDefaults {
		ns = pbnamespace.DefaultName
	}
	b.String(ns)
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

	entMeta := conf.GetEnterpriseMeta()
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	if err := validateNamespaceExistenceInPartition(tx, *entMeta, false); err != nil {
		return fmt.Errorf("cannot insert config entry into invalid namespace: %v", err)
	}

	return nil
}

func getAllConfigEntriesWithTxn(tx ReadTxn, entMeta *acl.EnterpriseMeta) (memdb.ResultIterator, error) {
	// TODO: accept non-pointer value
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}

	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return tx.Get(tableConfigEntries, indexID+"_prefix", entMeta.Partition)
	}
	return tx.Get(tableConfigEntries, indexID+"_prefix", entMeta)
}

func getAllConfigEntriesByKindWithTxn(tx ReadTxn, kind string) (memdb.ResultIterator, error) {
	return tx.Get(tableConfigEntries, indexKindOnly, kind)
}

func getConfigEntryKindsWithTxn(
	tx ReadTxn,
	kind string,
	entMeta *acl.EnterpriseMeta,
) (memdb.ResultIterator, error) {
	// TODO: accept non-pointer value
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	q := ConfigEntryKindQuery{Kind: kind, EnterpriseMeta: *entMeta}
	return tx.Get(tableConfigEntries, indexKind, q)
}

func configIntentionsConvertToList(iter memdb.ResultIterator, entMeta *acl.EnterpriseMeta) structs.Intentions {
	ns := entMeta.NamespaceOrDefault()
	nsWild := ns == structs.WildcardSpecifier
	ap := entMeta.PartitionOrDefault()

	var results structs.Intentions
	for v := iter.Next(); v != nil; v = iter.Next() {
		entry := v.(*structs.ServiceIntentionsConfigEntry)
		for _, src := range entry.Sources {
			ixn := entry.ToIntention(src)
			if ixn.SourcePartition != ap && ixn.DestinationPartition != ap {
				continue
			}

			if nsWild ||
				ixn.SourcePartition == ap && ixn.SourceNS == structs.WildcardSpecifier ||
				ixn.SourcePartition == ap && ixn.SourceNS == ns ||
				ixn.DestinationPartition == ap && ixn.DestinationNS == structs.WildcardSpecifier ||
				ixn.DestinationPartition == ap && ixn.DestinationNS == ns {
				results = append(results, ixn)
			}
		}
	}
	return results
}

// Exporting partitions returns the list of partition names that define the given partition as
// a consumer via exported-services.
func (s *Store) ExportingPartitions(ws memdb.WatchSet, partition string) (uint64, []string, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()

	return exportingPartitionsTxn(tx, ws, partition)
}

func exportingPartitionsTxn(tx ReadTxn, ws memdb.WatchSet, partition string) (uint64, []string, error) {
	_, allPartitions, err := partitionListTxn(tx, ws)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to list partitions: %v", err)
	}

	var maxIdx uint64
	var resp []string
	for _, part := range allPartitions {
		if part.Name == partition {
			continue
		}

		entMeta := acl.EnterpriseMeta{Partition: part.Name}
		_, raw, err := configEntryTxn(tx, ws, structs.ExportedServices, part.Name, &entMeta)
		if err != nil {
			return 0, nil, fmt.Errorf("failed to get service exports for partition %q: %v", part.Name, err)
		}
		if raw == nil {
			continue
		}
		entry := raw.(*structs.ExportedServicesConfigEntry)

	EntryLoop:

		for _, svc := range entry.Services {
			for _, consumer := range svc.Consumers {
				if consumer.Partition == partition {
					if entry.ModifyIndex > maxIdx {
						maxIdx = entry.ModifyIndex
					}
					resp = append(resp, entry.Partition)
					break EntryLoop
				}
			}
		}
	}
	return maxIdx, resp, nil
}

// getExportedServicesMatchServicesNames returns a list of service names that are considered matches when
// found in a list of exported-services config entries. A match is one of:
//   - the service name and namespace both match
//   - the service name is a wildcard and the namespace matches
//   - the service name is a wildcard and the namespace is a wildcard
// This value can be used to filter exported-services config entries for a given service name.
func getExportedServicesMatchServiceNames(serviceName string, entMeta *acl.EnterpriseMeta) []structs.ServiceName {
	return []structs.ServiceName{
		structs.NewServiceName(serviceName, entMeta),
		structs.NewServiceName(structs.WildcardSpecifier, entMeta),
		structs.NewServiceName(structs.WildcardSpecifier, entMeta.WithWildcardNamespace()),
	}
}
