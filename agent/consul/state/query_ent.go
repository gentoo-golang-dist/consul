// +build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

// indexFromQuery builds an index key where Query.Value is lowercase, and is
// a required value. An error is returned if the namespace is the wildcard
// namespace.
func indexFromQuery(arg interface{}) ([]byte, error) {
	q, ok := arg.(Query)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for Query index", arg)
	}

	if q.EnterpriseMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return nil, fmt.Errorf("cannot query using wildcard namespace")
	}

	var b indexBuilder
	// TODO(domains): b.String(q.EnterpriseMeta.DomainOrDefault())
	b.String(q.EnterpriseMeta.NamespaceOrDefault())
	b.String(strings.ToLower(q.Value))
	return b.Bytes(), nil
}

func prefixIndexFromQuery(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case *structs.EnterpriseMeta:
		if v != nil && v.Namespace == pbnamespace.WildcardName {
			return nil, nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case structs.EnterpriseMeta:
		if v.Namespace == pbnamespace.WildcardName {
			return nil, nil
		}

		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.NamespaceOrDefault())
		b.String(strings.ToLower(v.Value))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for Query prefix index", arg)
}

func indexFromUUIDQuery(raw interface{}) ([]byte, error) {
	q, ok := raw.(Query)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for UUIDQuery index", raw)
	}

	if q.EnterpriseMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return nil, fmt.Errorf("cannot query using wildcard namespace")
	}

	var b indexBuilder
	// TODO(domains):
	b.String(q.EnterpriseMeta.NamespaceOrDefault())

	uuid, err := uuidStringToBytes(q.Value)
	if err != nil {
		return nil, err
	}
	b.Raw(uuid)
	return b.Bytes(), nil
}
