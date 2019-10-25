// +build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/agentpb"
)

func (c *Client) ResolveEnterpriseNamespace(nsName string) (bool, *agentpb.Namespace, error) {
	return false, nil, nil
}
