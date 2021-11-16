//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (c *Client) ResolveEnterpriseNamespace(_ *structs.EnterpriseMeta) (bool, *pbnamespace.Namespace, error) {
	return false, nil, nil
}
