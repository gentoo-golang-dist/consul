// +build consulent

package state

import (
	"strings"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
)

func (s *Store) intentionListTxn(tx *txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	// Get all intentions
	iter, err := tx.Get(intentionsTableName, "id")
	if err != nil {
		return nil, err
	}

	if ns == agentpb.NamespaceWildcardName {
		return iter, nil
	}

	return memdb.NewFilterIterator(iter, func(raw interface{}) bool {
		ixn := raw.(*structs.Intention)
		if ixn.SourceNS == structs.WildcardSpecifier ||
			ixn.DestinationNS == structs.WildcardSpecifier ||
			ixn.SourceNS == ns ||
			ixn.DestinationNS == ns {
			return false
		}
		return true
	}), nil
}
