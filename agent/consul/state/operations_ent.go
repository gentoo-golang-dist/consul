// +build consulent

package state

import (
	"strings"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (s *Store) DeleteLockDelayNamespace(ns string) {
	s.lockDelay.DeleteNamespaceKey(ns)
}

func firstWithTxn(tx ReadTxn,
	table, index, idxVal string, entMeta *structs.EnterpriseMeta) (interface{}, error) {
	return tx.First(table, index, entMeta.NamespaceOrDefault(), idxVal)
}

func firstWatchWithTxn(tx ReadTxn,
	table, index, idxVal string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	return tx.FirstWatch(table, index, entMeta.NamespaceOrDefault(), idxVal)
}

// TODO: remove once all indexes are converted
func firstWatchCompoundWithTxn(tx ReadTxn,
	table, index string, entMeta *structs.EnterpriseMeta, idxVals ...interface{}) (<-chan struct{}, interface{}, error) {
	args := []interface{}{entMeta.NamespaceOrDefault()}
	args = append(args, idxVals...)
	return tx.FirstWatch(table, index, args...)
}

// This should only be called when multiple values are expected, like when listing items
// These kinds of operations are compatible with using a wildcard for the namespace
func getWithTxn(tx ReadTxn,
	table, index, idxVal string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {

	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	if ns == pbnamespace.WildcardName {
		return tx.Get(table, index, idxVal)
	}
	return tx.Get(table, index, ns, idxVal)
}

func getCompoundWithTxn(tx ReadTxn, table, index string,
	entMeta *structs.EnterpriseMeta, idxVals ...interface{}) (memdb.ResultIterator, error) {
	args := []interface{}{entMeta.NamespaceOrDefault()}
	args = append(args, idxVals...)
	return tx.Get(table, index, args...)
}
