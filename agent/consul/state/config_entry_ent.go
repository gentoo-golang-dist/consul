//go:build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbconfigentry"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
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
	schema.Indexes[indexID].Indexer = indexerSingleWithPrefix[any, structs.ConfigEntry, any]{
		readIndex:   indexFromConfigEntryKindName,
		writeIndex:  indexFromConfigEntryEnterprise,
		prefixIndex: indexFromConfigEntryKindName,
	}

	schema.Indexes[indexKind] = &memdb.IndexSchema{
		Name:         indexKind,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerMulti[ConfigEntryKindQuery, configEntryIndexable]{
			readIndex:       indexFromConfigEntryKindQueryEnterprise,
			writeIndexMulti: indexWithWildcardNamespaceAndPartition(indexKindFromConfigEntry),
		},
	}
	schema.Indexes[indexKindOnly] = &memdb.IndexSchema{
		Name:         indexKindOnly,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerSingle[any, any]{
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
func indexFromConfigEntryEnterprise(c structs.ConfigEntry) ([]byte, error) {
	if c.GetName() == "" || c.GetKind() == "" {
		return nil, errMissingValueForIndex
	}

	ei, ok := c.(enterpriseIndexable)
	if !ok {
		return nil, fmt.Errorf("type must be enterpriseIndexable: %T", c)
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
func indexFromConfigEntryKindQueryEnterprise(q ConfigEntryKindQuery) ([]byte, error) {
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

	if conf.GetKind() == structs.RateLimitIPConfig {
		q := ConfigEntryKindQuery{Kind: conf.GetKind(), EnterpriseMeta: *conf.GetEnterpriseMeta()}
		existing, err := tx.First(tableConfigEntries, indexKind, q)
		if err != nil {
			return fmt.Errorf("failed configuration lookup: %s", err)
		}
		if existing != nil {
			existingEntry := existing.(structs.ConfigEntry)
			if existingEntry != nil && existingEntry.GetName() != conf.GetName() {
				return fmt.Errorf("only one entry of kind %q is allowed", conf.GetKind())
			}
		}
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
			// It is necessary to convert potential empty strings to "default" so that
			// we are safely comparing them against `ns` and `ap` above which have also passed
			// through cleanup phases. Otherwise we will inadvertently filter out intentions
			// which were created before Admin Partitions existed.
			sp := ixn.SourcePartitionOrDefault()
			dp := ixn.DestinationPartitionOrDefault()
			sn := ixn.SourceNamespaceOrDefault()
			dn := ixn.DestinationNamespaceOrDefault()
			if sp != ap && dp != ap {
				continue
			}

			if nsWild ||
				sp == ap && sn == structs.WildcardSpecifier ||
				sp == ap && sn == ns ||
				dp == ap && dn == structs.WildcardSpecifier ||
				dp == ap && dn == ns {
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
		_, exports, err := getSimplifiedExportedServices(tx, ws, nil, entMeta)
		if err != nil {
			return 0, nil, err
		}
		if exports == nil {
			continue
		}

	EntryLoop:

		for _, svc := range exports.Services {
			for _, consumer := range svc.Consumers {
				if consumer.Partition == partition {
					if exports.ModifyIndex > maxIdx {
						maxIdx = exports.ModifyIndex
					}
					resp = append(resp, exports.Partition)
					break EntryLoop
				}
			}
		}
	}
	return maxIdx, resp, nil
}

// importedServicesForPartitionTxn returns a list of services that are imported into the
// specified partition from other partitions in the same datacenter. It does this by
// analyzing all exported-services config entries and filtering for those that list
// the target partition as a consumer.
func importedServicesForPartitionTxn(tx ReadTxn, ws memdb.WatchSet, partition string) (uint64, []*pbconfigentry.ImportedService, error) {
	partIdx, allPartitions, err := partitionListTxn(tx, ws)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to list partitions: %v", err)
	}

	maxIdx := partIdx // Start with partition list index
	var resp []*pbconfigentry.ImportedService

	// Track unique services to avoid duplicates (same service can be exported multiple times)
	seen := make(map[string]struct{})

	// Iterate through all partitions to find services they export to our target partition
	for _, part := range allPartitions {
		if part.Name == partition {
			// Skip the target partition itself - we're looking for imports FROM other partitions
			continue
		}

		entMeta := acl.EnterpriseMeta{Partition: part.Name}
		idx, exports, err := getSimplifiedExportedServices(tx, ws, nil, entMeta)
		if err != nil {
			return 0, nil, err
		}
		if exports == nil {
			continue
		}

		// Track the max index across all exported-services config entries
		if idx > maxIdx {
			maxIdx = idx
		}

		// Check each exported service to see if it's exported to our target partition
		for _, svc := range exports.Services {
			for _, consumer := range svc.Consumers {
				// Only include services exported to this specific partition
				if consumer.Partition == partition && consumer.Peer == "" {
					// Create unique key for deduplication
					key := fmt.Sprintf("%s:%s:%s", svc.Name, svc.Namespace, part.Name)
					if _, exists := seen[key]; !exists {
						seen[key] = struct{}{}
						resp = append(resp, &pbconfigentry.ImportedService{
							Service:         svc.Name,
							Namespace:       svc.Namespace,
							SourcePartition: part.Name,
						})
					}
					break // Found a match, no need to check other consumers for this service
				}
			}
		}
	}

	return maxIdx, resp, nil
}

// ImportedServicesForPartition returns a list of services that are imported into the
// specified partition from other partitions in the same datacenter.
func (s *Store) ImportedServicesForPartition(ws memdb.WatchSet, partition string) (uint64, []*pbconfigentry.ImportedService, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()
	return importedServicesForPartitionTxn(tx, ws, partition)
}
