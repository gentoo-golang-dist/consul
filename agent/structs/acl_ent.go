//go:build consulent
// +build consulent

package structs

import (
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/consul/acl"
)

var (
	EnterpriseACLPolicyGlobalManagement = fmt.Sprintf(enterpriseACLPolicyGlobal, "write")
	EnterpriseACLPolicyGlobalReadOnly   = fmt.Sprintf(enterpriseACLPolicyGlobal, "read")
)

const (
	ACLTokenServiceProvider ACLTokenIDType = "managed-service-provider"

	enterpriseACLPolicyGlobal = `
partition_prefix "" {
	mesh = "%[1]s"
	peering = "%[1]s"
	namespace "default" {
		node_prefix "" {
			policy = "%[1]s"
		}
		agent_prefix "" {
			policy = "%[1]s"
		}
	}
	namespace_prefix "" {
		acl = "%[1]s"
		identity_prefix "" {
			policy = "%[1]s"
			intentions = "%[1]s"
		}
		key_prefix "" {
			policy = "%[1]s"
		}
		node_prefix "" {
			# node policy is restricted to read within a namespace
			policy = "read"
		}
		session_prefix "" {
			policy = "%[1]s"
		}
		service_prefix "" {
			policy = "%[1]s"
			intentions = "%[1]s"
		}
	}
}
`

	ACLPolicyNamespaceManagement = `
policy = "write"

acl = "write"

identity_prefix "" {
	policy = "write"
	intentions = "write"
}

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
partition "%[1]s" {
	namespace "%[2]s" {
		service "%[3]s" {
			policy = "write"
		}
		service "%[3]s-sidecar-proxy" {
			policy = "write"
		}
		service_prefix "" {
			policy = "read"
		}
		node_prefix "" {
			policy = "read"
		}
	}
}`

	// A typical Consul node requires two permissions for itself.
	// node:write
	//    - register itself in the catalog
	//    - update its network coordinates
	//    - potentially used to delete services during anti-entropy
	// service:read
	//    - used during anti-entropy to discover all services that
	//      are registered to the node. That way the node can diff
	//      its local state against an accurate depiction of the
	//      remote state.
	//
	// For enterprise the service:read permissions should be allowed
	// for all namespaces in order for anti-entropy to work properly.
	aclPolicyTemplateNodeIdentity = `
partition "%[1]s" {
	namespace "default" {
		node "%[2]s" {
			policy = "write"
		}
	}

	namespace_prefix "" {
		service_prefix "" {
			policy = "read"
		}
	}
}
`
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
	AuthMethodNamespace string `json:",omitempty"`
}

func (authMeta *ACLAuthMethodEnterpriseMeta) FillWithEnterpriseMeta(meta *acl.EnterpriseMeta) {
	authMeta.AuthMethodNamespace = meta.NamespaceOrDefault()
}

func (authMeta *ACLAuthMethodEnterpriseMeta) ToEnterpriseMeta() *acl.EnterpriseMeta {
	return &acl.EnterpriseMeta{
		Namespace: authMeta.AuthMethodNamespace,
	}
}

func aclServiceIdentityRules(svc string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf(aclPolicyTemplateServiceIdentity, entMeta.PartitionOrDefault(), entMeta.NamespaceOrDefault(), svc)
}

func aclNodeIdentityRules(node string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf(aclPolicyTemplateNodeIdentity, entMeta.PartitionOrDefault(), node)
}

func (p *ACLPolicy) EnterprisePolicyMeta() *acl.EnterprisePolicyMeta {
	return &acl.EnterprisePolicyMeta{
		Partition: p.PartitionOrDefault(),
		Namespace: p.NamespaceOrDefault(),
	}
}

type ACLOIDCAuthURLParams struct {
	AuthMethod  string
	RedirectURI string
	ClientNonce string
	Meta        map[string]string `json:",omitempty"`
	acl.EnterpriseMeta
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
	acl.EnterpriseMeta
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
		case ns1 == acl.DefaultNamespaceName && ns2 != acl.DefaultNamespaceName:
			return true
		case ns1 != acl.DefaultNamespaceName && ns2 == acl.DefaultNamespaceName:
			return false
		case ns1 != ns2:
			return ns1 < ns2
		}

		return methods[i].Name < methods[j].Name
	})
}

type InternalOIDCAuthMethod struct {
	Name               string
	DisplayName        string `json:",omitempty"`
	Kind               string `json:",omitempty"`
	acl.EnterpriseMeta `mapstructure:",squash"`
}

func (t *ACLToken) NodeIdentityList() []*ACLNodeIdentity {
	if len(t.NodeIdentities) == 0 || t.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return nil
	}

	out := make([]*ACLNodeIdentity, 0, len(t.NodeIdentities))
	for _, n := range t.NodeIdentities {
		out = append(out, n.Clone())
	}
	return out
}

func (r *ACLRole) NodeIdentityList() []*ACLNodeIdentity {
	if len(r.NodeIdentities) == 0 || r.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return nil
	}

	out := make([]*ACLNodeIdentity, 0, len(r.NodeIdentities))
	for _, n := range r.NodeIdentities {
		out = append(out, n.Clone())
	}
	return out
}

type MSPTokenIdentity struct {
	accessorID string
	secretID   string
}

func NewMSPTokenIdentity(accessorID string, secretID string) *MSPTokenIdentity {
	return &MSPTokenIdentity{
		accessorID: accessorID,
		secretID:   secretID,
	}
}

func IsMSPTokenIdentity(ident ACLIdentity) bool {
	_, ok := ident.(*MSPTokenIdentity)
	return ok
}

func (id *MSPTokenIdentity) ID() string {
	return fmt.Sprintf(id.accessorID)
}

func (id *MSPTokenIdentity) SecretToken() string {
	return id.secretID
}

func (id *MSPTokenIdentity) PolicyIDs() []string {
	return nil
}

func (id *MSPTokenIdentity) RoleIDs() []string {
	return nil
}

func (id *MSPTokenIdentity) ServiceIdentityList() []*ACLServiceIdentity {
	return nil
}

func (id *MSPTokenIdentity) NodeIdentityList() []*ACLNodeIdentity {
	return nil
}

func (id *MSPTokenIdentity) TemplatedPolicyList() []*ACLTemplatedPolicy {
	return nil
}

func (id *MSPTokenIdentity) IsExpired(asOf time.Time) bool {
	return false
}

func (id *MSPTokenIdentity) IsLocal() bool {
	return true
}

func (id *MSPTokenIdentity) EnterpriseMetadata() *acl.EnterpriseMeta {
	// TODO(partitions): determine if this should change
	return DefaultEnterpriseMetaInDefaultPartition()
}

func PartitionIsAllowedInDatacenter(meta acl.EnterpriseMeta, datacenters []string, primaryDatacenter string) bool {
	if acl.EqualPartitions(meta.Partition, acl.DefaultPartitionName) {
		return true
	}
	switch len(datacenters) {
	case 0:
		return true
	case 1:
		return datacenters[0] == primaryDatacenter || datacenters[0] == ""
	default:
		return false
	}
}
