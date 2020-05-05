// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
)

const (
	ACLTokenServiceProvider ACLTokenIDType = "managed-service-provider"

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
	intentions = "write"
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

type ServiceProviderToken struct {
	AccessorID string `json:"accessor_id,omitempty" hcl:"accessor_id" mapstructure:"accessor_id"`
	SecretID   string `json:"secret_id,omitempty" hcl:"secret_id" mapstructure:"secret_id"`
}

type ACLAuthMethodEnterpriseFields struct {
	// Only valid to set on auth methods defined in the "default" namespace.
	NamespaceRules []*ACLAuthMethodNamespaceRule // order matters
}

type ACLAuthMethodNamespaceRule struct {
	// Selector is an expression that matches against verified identity
	// attributes returned from the auth method during login.
	Selector string

	// BindNamespace is the target namespace of the binding. Can be lightly
	// templated using HIL ${foo} syntax from available field names.
	//
	// If empty it's created in the same namespace as the auth method.
	BindNamespace string
}

type ACLAuthMethodEnterpriseMeta struct {
	AuthMethodNamespace string
}

func (authMeta *ACLAuthMethodEnterpriseMeta) FillWithEnterpriseMeta(meta *EnterpriseMeta) {
	authMeta.AuthMethodNamespace = meta.NamespaceOrDefault()
}

func (authMeta *ACLAuthMethodEnterpriseMeta) ToEnterpriseMeta() *EnterpriseMeta {
	return &EnterpriseMeta{
		Namespace: authMeta.AuthMethodNamespace,
	}
}

func aclServiceIdentityRules(svc string, entMeta *EnterpriseMeta) string {
	return fmt.Sprintf(aclPolicyTemplateServiceIdentity, entMeta.NamespaceOrDefault(), svc)
}

func (p *ACLPolicy) EnterprisePolicyMeta() *acl.EnterprisePolicyMeta {
	return &acl.EnterprisePolicyMeta{Namespace: p.NamespaceOrDefault()}
}

func (m *ACLAuthMethod) TargetEnterpriseMeta(desired *EnterpriseMeta) *EnterpriseMeta {
	if m.EnterpriseMeta.NamespaceOrDefault() == agentpb.NamespaceDefaultName && desired != nil {
		finalMeta := *desired
		finalMeta.Merge(&m.EnterpriseMeta)

		return &finalMeta
	}

	return &m.EnterpriseMeta
}
