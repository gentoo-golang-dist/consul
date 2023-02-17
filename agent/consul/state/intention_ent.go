//go:build consulent
// +build consulent

package state

import (
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

func intentionListTxn(tx ReadTxn, entMeta *acl.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	// Get all intentions
	iter, err := tx.Get(tableConnectIntentions, "id")
	if err != nil {
		return nil, err
	}

	if ns == pbnamespace.WildcardName {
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
