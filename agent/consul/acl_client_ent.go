//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (c *Client) ResolveEnterpriseNamespace(_ *acl.EnterpriseMeta) (bool, *pbnamespace.Namespace, error) {
	return false, nil, nil
}
