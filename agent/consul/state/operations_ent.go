// +build consulent

package state

import (
	"github.com/hashicorp/consul/agent/agentpb"
	"strings"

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

	return tx.First(table, index, ns, idxVal)
}

func firstWatchWithTxn(tx *memdb.Txn,
	table, index, idxVal string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {

	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	return tx.FirstWatch(table, index, ns, idxVal)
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
