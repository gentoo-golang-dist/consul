//go:build consulent
// +build consulent

package structs

import (
	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/acl"
)

// TestNodeService_Enterprise returns a *NodeService representing a valid regular service.
func TestNodeService_Enterprise(t testing.T) *NodeService {
	return &NodeService{
		Kind:           ServiceKindTypical,
		Service:        "web",
		Port:           8080,
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
}

func TestNodeServiceAlternate_Enterprise(t testing.T) *NodeService {
	return &NodeService{
		Kind:    ServiceKindTypical,
		Service: "web",
		Port:    8080,
		TaggedAddresses: map[string]ServiceAddress{
			TaggedAddressWAN: {Address: "172.217.20.20", Port: 8080},
		},
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
}
