//go:build consulent
// +build consulent

package state

import (
	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
)

func (s *Store) DeleteLockDelayNamespace(ns string) {
	s.lockDelay.DeleteNamespaceKey(ns)
}

func getCompoundWithTxn(tx ReadTxn, table, index string,
	entMeta *structs.EnterpriseMeta, idxVals ...interface{}) (memdb.ResultIterator, error) {
	args := []interface{}{entMeta.NamespaceOrDefault()}
	args = append(args, idxVals...)
	return tx.Get(table, index, args...)
}
