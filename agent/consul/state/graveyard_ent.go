// +build consulent

package state

import (
	"fmt"
	"github.com/hashicorp/go-memdb"
)

func (g *Graveyard) insertTombstoneWithTxn(tx *memdb.Txn,
	table string, stone *Tombstone, updateMax bool) error {

	stone.Namespace = stone.EnterpriseMeta.NamespaceOrDefault()
	if err := tx.Insert("tombstones", stone); err != nil {
		return err
	}

	// Update the indexes
	// updateMax is used if restoring from a snapshot, since entries are not guaranteed to be restored in order
	if updateMax {
		if err := indexUpdateMaxTxn(tx, stone.Index, "tombstones"); err != nil {
			return fmt.Errorf("failed updating tombstone index: %v", err)
		}
		if err := indexUpdateMaxTxn(tx, stone.Index, tombstoneNamespaceIndexName(stone.Namespace)); err != nil {
			return fmt.Errorf("failed updating namespaced tombstone index: %v", err)
		}

	} else {
		if err := tx.Insert("index", &IndexEntry{"tombstones", stone.Index}); err != nil {
			return fmt.Errorf("failed updating tombstone index: %s", err)
		}

		entry := IndexEntry{tombstoneNamespaceIndexName(stone.EnterpriseMeta.NamespaceOrDefault()), stone.Index}
		if err := tx.Insert("index", &entry); err != nil {
			return fmt.Errorf("failed updating tombstone index: %s", err)
		}
	}
	return nil
}

func tombstoneNamespaceIndexName(ns string) string {
	return fmt.Sprintf("tombstones.%s", ns)
}
