// +build consulent

package consul

import (
	"log"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/sentinel"
)

func newEnterpriseACLConfig(logger *log.Logger) *acl.EnterpriseACLConfig {
	return &acl.EnterpriseACLConfig{
		DefaultNamespaceName: agentpb.NamespaceDefaultName,
		Sentinel:             sentinel.New(logger),
	}
}
