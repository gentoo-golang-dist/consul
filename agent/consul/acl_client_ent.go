// +build consulent

package consul

import (
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (c *Client) ResolveEnterpriseNamespace(nsName string) (bool, *pbnamespace.Namespace, error) {
	return false, nil, nil
}
