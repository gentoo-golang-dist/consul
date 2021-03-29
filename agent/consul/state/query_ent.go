// +build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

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
