// +build consulent

package structs

import (
	"fmt"
	"sort"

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

	// Will fix with a PR after the merge
	aclPolicyTemplateNodeIdentity = `
node "%[1]s" {
	policy = "write"
}
service_prefix "" {
	policy = "read"
}`
)

type ServiceProviderToken struct {
	AccessorID string `json:"accessor_id,omitempty" hcl:"accessor_id" mapstructure:"accessor_id"`
	SecretID   string `json:"secret_id,omitempty" hcl:"secret_id" mapstructure:"secret_id"`
}

type ACLAuthMethodEnterpriseFields struct {
	// NamespaceRules are only valid to set on auth methods defined in the
	// "default" namespace.  Order matters.
	NamespaceRules []*ACLAuthMethodNamespaceRule `json:",omitempty"`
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

type ACLOIDCAuthURLParams struct {
	AuthMethod  string
	RedirectURI string
	ClientNonce string
	Meta        map[string]string `json:",omitempty"`
	EnterpriseMeta
}

type ACLOIDCAuthURLRequest struct {
	Auth       *ACLOIDCAuthURLParams
	Datacenter string // The datacenter to perform the request within
	WriteRequest
}

func (r *ACLOIDCAuthURLRequest) RequestDatacenter() string {
	return r.Datacenter
}

type ACLOIDCAuthURLResponse struct {
	AuthURL string
}

type ACLOIDCCallbackParams struct {
	AuthMethod  string
	State       string
	Code        string
	ClientNonce string
	EnterpriseMeta
}

type ACLOIDCCallbackRequest struct {
	Auth       *ACLOIDCCallbackParams
	Datacenter string // The datacenter to perform the request within
	WriteRequest
}

func (r *ACLOIDCCallbackRequest) RequestDatacenter() string {
	return r.Datacenter
}

type InternalOIDCAuthMethodListResponse struct {
	AuthMethods InternalOIDCAuthMethods
	QueryMeta
}

type InternalOIDCAuthMethods []*InternalOIDCAuthMethod

func (methods InternalOIDCAuthMethods) Sort() {
	sort.Slice(methods, func(i, j int) bool {
		ns1 := methods[i].EnterpriseMeta.NamespaceOrDefault()
		ns2 := methods[j].EnterpriseMeta.NamespaceOrDefault()
		switch {
		case ns1 == agentpb.NamespaceDefaultName && ns2 != agentpb.NamespaceDefaultName:
			return true
		case ns1 != agentpb.NamespaceDefaultName && ns2 == agentpb.NamespaceDefaultName:
			return false
		case ns1 != ns2:
			return ns1 < ns2
		}

		return methods[i].Name < methods[j].Name
	})
}

type InternalOIDCAuthMethod struct {
	Name           string
	DisplayName    string `json:",omitempty"`
	Kind           string `json:",omitempty"`
	EnterpriseMeta `mapstructure:",squash"`
}

func (t *ACLToken) NodeIdentityList() []*ACLNodeIdentity {
	if len(t.NodeIdentities) == 0 {
		return nil
	}

	out := make([]*ACLNodeIdentity, 0, len(t.NodeIdentities))
	for _, n := range t.NodeIdentities {
		out = append(out, n.Clone())
	}
	return out
}

func (r *ACLRole) NodeIdentityList() []*ACLNodeIdentity {
	if len(r.NodeIdentities) == 0 {
		return nil
	}

	out := make([]*ACLNodeIdentity, 0, len(r.NodeIdentities))
	for _, n := range r.NodeIdentities {
		out = append(out, n.Clone())
	}
	return out
}
