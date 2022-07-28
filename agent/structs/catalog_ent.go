//go:build consulent
// +build consulent

package structs

import "github.com/hashicorp/consul/acl"

func IsConsulServiceID(id ServiceID) bool {
	return id.ID == ConsulServiceID &&
		// the consul service is 1:1 with a node, which is not namespaced
		id.NamespaceOrDefault() == acl.DefaultNamespaceName
}

func IsSerfCheckID(id CheckID) bool {
	return id.ID == SerfCheckID &&
		// serf checks are attached to a node, which is not namespaced
		id.NamespaceOrDefault() == acl.DefaultNamespaceName
}
