// +build consulent

package structs

import (
	"github.com/mitchellh/go-testing-interface"
)

// TestNodeService_Enterprise returns a *NodeService representing a valid regular service.
func TestNodeService_Enterprise(t testing.T) *NodeService {
	return &NodeService{
		Kind:           ServiceKindTypical,
		Service:        "web",
		Port:           8080,
		EnterpriseMeta: EnterpriseMeta{Namespace: "foo"},
	}
}
