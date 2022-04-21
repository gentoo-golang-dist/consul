//go:build consulent
// +build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func prefixIndexFromQuery(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		if v != nil && v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		if v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		if v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}
		b.String(v.NamespaceOrDefault())
		if v.Value != "" {
			b.String(strings.ToLower(v.Value))
		}
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

// TODO(peering): Any codepaths that pass EnterpriseMeta to prefixIndexFromQueryWithPeer will only be able to look at
// local resources, and not be able to query imported services from a specific peer. We should refactor those paths to
// use the Query object instead.
func prefixIndexFromQueryWithPeer(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		b.String(structs.LocalPeerKeyword)
		if v != nil && v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		b.String(structs.LocalPeerKeyword)
		if v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		peername := v.PeerOrEmpty()
		if peername == "" {
			b.String(strings.ToLower(structs.LocalPeerKeyword))
		} else {
			b.String(strings.ToLower(peername))
		}
		if v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}
		b.String(v.NamespaceOrDefault())
		if v.Value != "" {
			b.String(strings.ToLower(v.Value))
		}
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

func prefixIndexFromQueryWithPeerNoNamespace(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		b.String(structs.LocalPeerKeyword)
		return b.Bytes(), nil
	case acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		b.String(structs.LocalPeerKeyword)
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		peername := v.PeerOrEmpty()
		if peername == "" {
			b.String(strings.ToLower(structs.LocalPeerKeyword))
		} else {
			b.String(strings.ToLower(peername))
		}
		if v.Value == "" {
			return b.Bytes(), nil
		}
		b.String(strings.ToLower(v.Value))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

func prefixIndexFromQueryNoNamespace(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		b.String(strings.ToLower(v.Value))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

func prefixIndexFromUUIDQueryWithPeerNoNamespace(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		b.String(structs.LocalPeerKeyword)
		return b.Bytes(), nil
	case acl.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		b.String(structs.LocalPeerKeyword)
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		peername := v.PeerOrEmpty()
		if peername == "" {
			b.String(strings.ToLower(structs.LocalPeerKeyword))
		} else {
			b.String(strings.ToLower(peername))
		}
		buf, err := variableLengthUUIDStringToBytes(v.Value)
		if err != nil {
			return nil, err
		}
		b.Raw(buf)
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

// indexFromAuthMethodQuery builds an index key where Query.Value is lowercase, and is
// a required value.
func indexFromAuthMethodQuery(arg interface{}) ([]byte, error) {
	q, ok := arg.(AuthMethodQuery)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for AuthMethodQuery index", arg)
	}

	var b indexBuilder
	b.String(strings.ToLower(q.Value))
	b.String(strings.ToLower(q.AuthMethodEntMeta.NamespaceOrDefault()))

	return b.Bytes(), nil
}
