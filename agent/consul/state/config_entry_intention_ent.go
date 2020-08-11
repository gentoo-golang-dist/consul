// +build consulent

package state

import (
	"github.com/hashicorp/consul/agent/structs"
)

func getIntentionPrecedenceMatchServiceNames(serviceName string, entMeta *structs.EnterpriseMeta) []structs.ServiceName {
	ns := entMeta.NamespaceOrDefault()

	if ns == structs.WildcardSpecifier { // double wildcard requested
		return []structs.ServiceName{
			structs.NewServiceName(structs.WildcardSpecifier, structs.WildcardEnterpriseMeta()),
		}
	}

	if serviceName == structs.WildcardSpecifier {
		return []structs.ServiceName{
			structs.NewServiceName(structs.WildcardSpecifier, entMeta),
			structs.NewServiceName(structs.WildcardSpecifier, structs.WildcardEnterpriseMeta()),
		}
	}

	return []structs.ServiceName{
		structs.NewServiceName(serviceName, entMeta),
		structs.NewServiceName(structs.WildcardSpecifier, entMeta),
		structs.NewServiceName(structs.WildcardSpecifier, structs.WildcardEnterpriseMeta()),
	}
}
