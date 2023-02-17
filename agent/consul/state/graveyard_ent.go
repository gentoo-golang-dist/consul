//go:build consulent
// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

func (g *Graveyard) insertTombstoneWithTxn(tx WriteTxn,
	_ string, stone *Tombstone, updateMax bool) error {

	stone.EnterpriseMeta.Normalize()
	if err := tx.Insert("tombstones", stone); err != nil {
		return err
	}

	// Update the indexes
	// updateMax is used if restoring from a snapshot, since entries are not guaranteed to be restored in order
	if updateMax {
		if err := indexUpdateMaxTxn(tx, stone.Index, partitionedIndexEntryName(tableTombstones, stone.PartitionOrDefault())); err != nil {
			return fmt.Errorf("failed updating partitioned tombstone index: %w", err)
		}
		if err := indexUpdateMaxTxn(tx, stone.Index, partitionedAndNamespacedIndexEntryName(tableTombstones, &stone.EnterpriseMeta)); err != nil {
			return fmt.Errorf("failed updating partitioned and namespaced tombstone index: %w", err)
		}

	} else {
		indexEntry := IndexEntry{partitionedIndexEntryName(tableTombstones, stone.PartitionOrDefault()), stone.Index}
		if err := tx.Insert(tableIndex, &indexEntry); err != nil {
			return fmt.Errorf("failed partitioned updating tombstone index: %s", err)
		}

		indexEntry = IndexEntry{partitionedAndNamespacedIndexEntryName(tableTombstones, &stone.EnterpriseMeta), stone.Index}
		if err := tx.Insert(tableIndex, &indexEntry); err != nil {
			return fmt.Errorf("failed updating partitioned and namespaced tombstone index: %w", err)
		}
	}
	return nil
}

// GetMaxIndexTxn returns the highest index tombstone whose key matches the
// given context, using a prefix match.
func (g *Graveyard) GetMaxIndexTxn(tx ReadTxn, prefix string, entMeta *acl.EnterpriseMeta) (uint64, error) {
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	ns := entMeta.NamespaceOrDefault()
	var metas []acl.EnterpriseMeta
	if ns != pbnamespace.WildcardName {
		metas = []acl.EnterpriseMeta{*entMeta}
	} else {
		var err error
		_, nsRaw, err := namespaceListTxn(tx, nil, entMeta.PartitionOrDefault())
		if err != nil {
			return 0, fmt.Errorf("failed to lookup metas: %v", err)
		}

		for _, ns := range nsRaw {
			e := entMeta
			e.Namespace = ns.Name
			metas = append(metas, *e)
		}
	}

	var lindex uint64
	for _, m := range metas {
		q := Query{Value: prefix, EnterpriseMeta: m}
		stones, err := tx.Get(tableTombstones, indexID+"_prefix", q)
		if err != nil {
			return 0, fmt.Errorf("failed querying tombstones: %s", err)
		}
		for stone := stones.Next(); stone != nil; stone = stones.Next() {
			s := stone.(*Tombstone)
			if s.Index > lindex {
				lindex = s.Index
			}
		}
	}
	return lindex, nil
}
