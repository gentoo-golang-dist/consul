// +build consulent

package state

import (
	"strings"

	"github.com/hashicorp/consul/agent/agentpb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-memdb"
)

func (s *Store) DeleteLockDelayNamespace(ns string) {
	s.lockDelay.DeleteNamespaceKey(ns)
}

func firstWithTxn(tx *memdb.Txn,
	table, index, idxVal string, entMeta *structs.EnterpriseMeta) (interface{}, error) {

	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	return tx.First(table, index, entMeta.NamespaceOrDefault(), idxVal)
}

func firstWatchWithTxn(tx *memdb.Txn,
	table, index, idxVal string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	return tx.FirstWatch(table, index, entMeta.NamespaceOrDefault(), idxVal)
}

func firstWatchCompoundWithTxn(tx *memdb.Txn,
	table, index string, entMeta *structs.EnterpriseMeta, idxVals ...interface{}) (<-chan struct{}, interface{}, error) {
	args := []interface{}{entMeta.NamespaceOrDefault()}
	args = append(args, idxVals...)
	return tx.FirstWatch(table, index, args...)
}

// This should only be called when multiple values are expected, like when listing items
// These kinds of operations are compatible with using a wildcard for the namespace
func getWithTxn(tx *memdb.Txn,
	table, index, idxVal string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {

	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	if ns == agentpb.NamespaceWildcardName {
		return tx.Get(table, index, idxVal)
	}
	return tx.Get(table, index, ns, idxVal)
}

func getCompoundWithTxn(tx *memdb.Txn, table, index string,
	entMeta *structs.EnterpriseMeta, idxVals ...interface{}) (memdb.ResultIterator, error) {
	args := []interface{}{entMeta.NamespaceOrDefault()}
	args = append(args, idxVals...)
	return tx.Get(table, index, args...)
}
