// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
)

const (
	EnterpriseACLPolicyGlobalManagement = `
namespace_prefix "" {
	acl = "write"
	key_prefix "" {
		policy = "write"
	}
	node_prefix "" {
		# node policy is restricted to read within a namespace
		policy = "read"
	}
	session_prefix "" {
		policy = "write"
	}
	service_prefix "" {
		policy = "write"
		intentions = "write"
	}
}
`

	ACLPolicyNamespaceManagement = `
acl = "write"

key_prefix "" {
	policy = "write"
}	

node_prefix "" {
	# node policy is restricted to read within a namespace
	policy = "read"
}

session_prefix "" {
	policy = "write"
}

service_prefix "" {
	policy = "write"
}
`
	// aclPolicyTemplateServiceIdentity is the template used for synthesizing
	// policies for service identities.
	aclPolicyTemplateServiceIdentity = `
namespace "%[1]s" {
	service "%[2]s" {
		policy = "write"
	}
	service "%[2]s-sidecar-proxy" {
		policy = "write"
	}
	service_prefix "" {
		policy = "read"
	}
	node_prefix "" {
		policy = "read"
	}
}`
)

func aclServiceIdentityRules(svc string, entMeta *EnterpriseMeta) string {
	return fmt.Sprintf(aclPolicyTemplateServiceIdentity, entMeta.NamespaceOrDefault(), svc)
}

func (p *ACLPolicy) EnterprisePolicyMeta() *acl.EnterprisePolicyMeta {
	return &acl.EnterprisePolicyMeta{Namespace: p.NamespaceOrDefault()}
}
