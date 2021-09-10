// +build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func prefixIndexFromQuery(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		if v != nil && v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		if v.Namespace == pbnamespace.WildcardName {
			return b.Bytes(), nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		b.String(v.NamespaceOrDefault())
		b.String(strings.ToLower(v.Value))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

func prefixIndexFromQueryNoNamespace(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		b.String(strings.ToLower(v.Value))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

func prefixIndexFromUUIDQueryNoNamespace(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.PartitionOrDefault())
		buf, err := variableLengthUUIDStringToBytes(v.Value)
		if err != nil {
			return nil, err
		}
		b.Raw(buf)
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

func prefixIndexFromServiceNameAsString(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case string:
		if v == "" {
			v = pbpartition.DefaultName
		}
		b.String(strings.ToLower(v))
		return b.Bytes(), nil
	case *structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case structs.EnterpriseMeta:
		b.String(v.PartitionOrDefault())
		return b.Bytes(), nil
	case structs.ServiceName:
		b.String(v.PartitionOrDefault())
		b.String(strings.ToLower(v.String()))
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
