// +build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func kvsIndexer() *memdb.CompoundIndex {
	return &memdb.CompoundIndex{
		Indexes: []memdb.Indexer{
			&memdb.StringFieldIndex{
				Field: "Namespace",
			},
			&memdb.StringFieldIndex{
				Field:     "Key",
				Lowercase: false,
			},
		},
	}
}

func kvsListEntriesTxn(tx ReadTxn, ws memdb.WatchSet, prefix string, entMeta *structs.EnterpriseMeta) (uint64, structs.DirEntries, error) {
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	// Note that for wildcard namespace queries we iterate over each namespace.
	// The kv table does not use CompoundMultiIndex because the "id" index requires a SingleIndexer.
	// To use a CompoundMultiIndex we would need to move all operations to a different index like "keys"
	// and the "id" index (required by memdb) would be unused.
	// That deviates from how we typically use the state store, so the change wasn't made.
	var namespaces []string
	if ns != pbnamespace.WildcardName {
		namespaces = []string{ns}
	} else {
		var err error
		_, nsRaw, err := namespaceListTxn(tx, nil, entMeta.PartitionOrDefault())
		if err != nil {
			return 0, nil, fmt.Errorf("failed to lookup namespaces: %v", err)
		}

		for _, ns := range nsRaw {
			namespaces = append(namespaces, ns.Name)
		}
	}

	var ents structs.DirEntries
	var lindex uint64

	for _, ns := range namespaces {
		entries, err := tx.Get("kvs", "id_prefix", ns, prefix)
		if err != nil {
			return 0, nil, fmt.Errorf("failed kvs lookup: %s", err)
		}
		ws.Add(entries.WatchCh())

		// Gather all of the keys found in the namespace
		for entry := entries.Next(); entry != nil; entry = entries.Next() {
			e := entry.(*structs.DirEntry)
			ents = append(ents, e)
			if e.ModifyIndex > lindex {
				lindex = e.ModifyIndex
			}
		}
	}

	return lindex, ents, nil
}

func insertKVTxn(tx WriteTxn, entry *structs.DirEntry, updateMax bool, restore bool) error {
	entry.Namespace = entry.EnterpriseMeta.NamespaceOrDefault()
	entry.Namespace = strings.ToLower(entry.Namespace)

	if err := validateNamespaceExistenceInPartition(tx, entry.EnterpriseMeta, restore); err != nil {
		return fmt.Errorf("cannot insert KV entry into invalid namespace: %v", err)
	}

	if err := tx.Insert("kvs", entry); err != nil {
		return err
	}

	// Update the indexes
	// updateMax is used if restoring from a snapshot, since entries are not guaranteed to be restored in order
	if updateMax {
		if err := indexUpdateMaxTxn(tx, entry.ModifyIndex, "kvs"); err != nil {
			return fmt.Errorf("failed updating kvs index: %v", err)
		}

		if err := indexUpdateMaxTxn(tx, entry.ModifyIndex, kvsNamespaceIndexName(entry.Namespace)); err != nil {
			return fmt.Errorf("failed updating namespaced kvs index: %v", err)
		}
	} else {
		if err := tx.Insert(tableIndex, &IndexEntry{"kvs", entry.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating kvs index: %s", err)
		}

		entry := IndexEntry{kvsNamespaceIndexName(entry.EnterpriseMeta.NamespaceOrDefault()), entry.ModifyIndex}
		if err := tx.Insert(tableIndex, &entry); err != nil {
			return fmt.Errorf("failed updating namespaced kvs index: %s", err)
		}
	}
	return nil
}

func kvsDeleteWithEntry(tx WriteTxn, entry *structs.DirEntry, idx uint64) error {
	// Delete the entry and update the index.
	if err := tx.Delete("kvs", entry); err != nil {
		return fmt.Errorf("failed deleting kvs entry: %s", err)
	}

	if err := tx.Insert(tableIndex, &IndexEntry{"kvs", idx}); err != nil {
		return fmt.Errorf("failed updating kvs index: %s", err)
	}

	if err := tx.Insert(tableIndex, &IndexEntry{
		kvsNamespaceIndexName(entry.EnterpriseMeta.NamespaceOrDefault()),
		idx,
	}); err != nil {
		return fmt.Errorf("failed updating kvs index: %s", err)
	}

	return nil
}

// kvsDeleteTreeTxn is the inner method that does a recursive delete inside an
// existing transaction.
func (s *Store) kvsDeleteTreeTxn(tx WriteTxn, idx uint64, prefix string, entMeta *structs.EnterpriseMeta) error {
	pfx, err := s.treePrefix(prefix, entMeta)
	if err != nil {
		return err
	}

	// For prefix deletes, only insert one tombstone and delete the entire subtree
	deleted, err := tx.DeletePrefix("kvs", "id_prefix", pfx)
	if err != nil {
		return fmt.Errorf("failed recursive deleting kvs entry: %s", err)
	}

	if deleted {
		if prefix != "" { // don't insert a tombstone if the entire tree is deleted, all watchers on keys will see the max_index of the tree
			if err := s.kvsGraveyard.InsertTxn(tx, prefix, idx, entMeta); err != nil {
				return fmt.Errorf("failed adding to graveyard: %s", err)
			}
		}

		if err := tx.Insert(tableIndex, &IndexEntry{"kvs", idx}); err != nil {
			return fmt.Errorf("failed updating index: %s", err)
		}

		if err := tx.Insert(tableIndex, &IndexEntry{
			kvsNamespaceIndexName(entMeta.NamespaceOrDefault()),
			idx,
		}); err != nil {
			return fmt.Errorf("failed updating kvs index: %s", err)
		}
	}
	return nil
}

func (s *Store) treePrefix(prefix string, entMeta *structs.EnterpriseMeta) (string, error) {
	// DeletePrefix does not accept multiple index values, so get the namespaced prefix and feed that in
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	indexer := kvsIndexer()
	pfx, err := indexer.PrefixFromArgs(ns, prefix)
	if err != nil {
		return "", fmt.Errorf("failed to get namespaced prefix: %v", err)
	}
	return string(pfx), nil
}

func kvsMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) uint64 {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, "kvs", "tombstones")
	}
	return maxIndexTxn(tx, kvsNamespaceIndexName(ns), tombstoneNamespaceIndexName(ns))
}

func kvsNamespaceIndexName(ns string) string {
	return fmt.Sprintf("kvs.%s", ns)
}
