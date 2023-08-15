//go:build consulent
// +build consulent

package state

import (
	"bytes"
	"fmt"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

func kvsIndexer() indexerSingleWithPrefix[singleValueID, singleValueID, any] {
	return indexerSingleWithPrefix[singleValueID, singleValueID, any]{
		readIndex:   indexWithEnterpriseIndexable(indexFromIDValue),
		writeIndex:  indexWithEnterpriseIndexable(indexFromIDValue),
		prefixIndex: prefixIndexForIDValue,
	}
}

func prefixIndexForIDValue(arg interface{}) ([]byte, error) {

	switch v := arg.(type) {
	// DeletePrefix always uses a string, pass it along unmodified
	case string:
		return []byte(v), nil
	case singleValueID:
		return indexWithEnterpriseIndexable(func(i enterpriseIndexable) ([]byte, error) {
			var b indexBuilder
			if v.IDValue() != "" {
				// Omit null terminator, because we want to prefix match keys
				b.String(v.IDValue())
			}
			prefix := bytes.Trim(b.Bytes(), "\x00")
			return prefix, nil
		})(v)
	}
	return nil, fmt.Errorf("unexpected type %T for singleValueID prefix index", arg)
}

func kvsListEntriesTxn(
	tx ReadTxn,
	ws memdb.WatchSet,
	prefix string,
	entMeta acl.EnterpriseMeta,
) (uint64, structs.DirEntries, error) {
	ns := entMeta.NamespaceOrDefault()

	// Note that for wildcard namespace queries we iterate over each namespace.
	// The kv table does not use CompoundMultiIndex because the "id" index requires a SingleIndexer.
	// To use a CompoundMultiIndex we would need to move all operations to a different index like "keys"
	// and the "id" index (required by memdb) would be unused.
	// That deviates from how we typically use the state store, so the change wasn't made.
	var metas []acl.EnterpriseMeta
	if ns != pbnamespace.WildcardName {
		metas = []acl.EnterpriseMeta{entMeta}
	} else {
		var err error
		_, nsRaw, err := namespaceListTxn(tx, nil, entMeta.PartitionOrDefault())
		if err != nil {
			return 0, nil, fmt.Errorf("failed to lookup namespaces: %v", err)
		}

		for _, ns := range nsRaw {
			e := entMeta
			e.Namespace = ns.Name
			metas = append(metas, e)
		}
	}

	var ents structs.DirEntries
	var lindex uint64

	for _, meta := range metas {
		var entries memdb.ResultIterator
		var err error

		q := Query{Value: prefix, EnterpriseMeta: meta}
		entries, err = tx.Get(tableKVs, indexID+"_prefix", q)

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
	entry.EnterpriseMeta.Normalize()

	if err := validateNamespaceExistenceInPartition(tx, entry.EnterpriseMeta, restore); err != nil {
		return fmt.Errorf("cannot insert KV entry into invalid namespace: %v", err)
	}

	if err := tx.Insert(tableKVs, entry); err != nil {
		return err
	}

	// Update the indexes
	// updateMax is used if restoring from a snapshot, since entries are not guaranteed to be restored in order
	if updateMax {

		if err := indexUpdateMaxTxn(tx, entry.ModifyIndex, partitionedIndexEntryName(tableKVs, entry.PartitionOrDefault())); err != nil {
			return fmt.Errorf("failed updating partitioned kvs index: %s", err)
		}

		if err := indexUpdateMaxTxn(tx, entry.ModifyIndex, partitionedAndNamespacedIndexEntryName(tableKVs, &entry.EnterpriseMeta)); err != nil {
			return fmt.Errorf("failed updating namespaced kvs index: %s", err)
		}
	} else {
		if err := tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableKVs, entry.PartitionOrDefault()), entry.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating partitioned kvs index: %s", err)
		}

		if err := tx.Insert(tableIndex, &IndexEntry{partitionedAndNamespacedIndexEntryName(tableKVs, &entry.EnterpriseMeta), entry.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating partitioned kvs index: %s", err)
		}
	}
	return nil
}

func kvsDeleteWithEntry(tx WriteTxn, entry *structs.DirEntry, idx uint64) error {
	// Delete the entry and update the index.
	if err := tx.Delete(tableKVs, entry); err != nil {
		return fmt.Errorf("failed deleting kvs entry: %s", err)
	}

	if err := tx.Insert(tableIndex, &IndexEntry{
		partitionedIndexEntryName(tableKVs, entry.PartitionOrDefault()),
		idx,
	}); err != nil {
		return fmt.Errorf("failed updating kvs index: %s", err)
	}

	if err := tx.Insert(tableIndex, &IndexEntry{
		partitionedAndNamespacedIndexEntryName(tableKVs, &entry.EnterpriseMeta),
		idx,
	}); err != nil {
		return fmt.Errorf("failed updating kvs index: %s", err)
	}

	return nil
}

// kvsDeleteTreeTxn is the inner method that does a recursive delete inside an
// existing transaction.
func (s *Store) kvsDeleteTreeTxn(tx WriteTxn, idx uint64, prefix string, entMeta *acl.EnterpriseMeta) error {
	key := prefixKey(entMeta, prefix)

	// For prefix deletes, only insert one tombstone and delete the entire subtree
	deleted, err := tx.DeletePrefix(tableKVs, indexID+"_prefix", key)
	if err != nil {
		return fmt.Errorf("failed recursive deleting kvs entry: %s", err)
	}

	if deleted {
		if prefix != "" { // don't insert a tombstone if the entire tree is deleted, all watchers on keys will see the max_index of the tree
			if err := s.kvsGraveyard.InsertTxn(tx, prefix, idx, entMeta); err != nil {
				return fmt.Errorf("failed adding to graveyard: %s", err)
			}
		}
		if err := tx.Insert(tableIndex, &IndexEntry{
			partitionedIndexEntryName(tableKVs, entMeta.PartitionOrDefault()),
			idx,
		}); err != nil {
			return fmt.Errorf("failed updating kvs index: %s", err)
		}
		if err := tx.Insert(tableIndex, &IndexEntry{
			partitionedAndNamespacedIndexEntryName(tableKVs, entMeta),
			idx,
		}); err != nil {
			return fmt.Errorf("failed updating kvs index: %s", err)
		}
	}
	return nil
}

func prefixKey(entMeta *acl.EnterpriseMeta, prefix string) string {
	// DeletePrefix requires building the index ourselves.
	var b indexBuilder
	b.String(entMeta.PartitionOrDefault())
	b.String(entMeta.NamespaceOrDefault())
	// Omit null terminator, because we want to prefix match keys
	(*bytes.Buffer)(&b).WriteString(prefix)
	key := string(b.Bytes())
	return key
}

func kvsMaxIndex(tx ReadTxn, entMeta acl.EnterpriseMeta) uint64 {
	ap := entMeta.PartitionOrDefault()
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableKVs, ap), partitionedIndexEntryName(tableTombstones, ap))
	}
	return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(tableKVs, &entMeta), partitionedAndNamespacedIndexEntryName(tableTombstones, &entMeta))
}
