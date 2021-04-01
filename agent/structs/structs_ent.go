// +build consulent

package structs

import (
	"fmt"
	"hash"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbtenant"
	"github.com/hashicorp/consul/sentinel"
)

// Enterprise-only
const (
	LicenseRequestType                 MessageType = 64
	NamespaceWriteRequestType                      = 65
	NamespaceDeleteRequestType                     = 66
	NamespaceDeletionStatusRequestType             = 67
	LicenseDeleteRequestType                       = 68
	TenantWriteRequestType                         = 69
	TenantDeleteRequestType                        = 70
)

var requestTypeEnterpriseStrings = map[MessageType]string{
	LicenseRequestType:                 "License",
	NamespaceWriteRequestType:          "Namespace",
	NamespaceDeleteRequestType:         "NamespaceDelete",
	NamespaceDeletionStatusRequestType: "NamespaceDeletionStatus",
	LicenseDeleteRequestType:           "LicenseDelete",
	TenantWriteRequestType:             "Tenant",
	TenantDeleteRequestType:            "TenantDelete",
}

// EnterpriseMeta contains common Consul Enterprise specific metadata
// about data stored in in Raft/FSM
//
// NOTES:
// * We rely on this struct being "comparable" in the agent/local state
//   Basically its used as a part of a struct that is used as a map key
//   and we do equality operations on it with ==. The compiler SHOULD
//   complain if incompatible fields are added but if it does, this is why.
type EnterpriseMeta struct {
	// Tenant is the Consul Enterprise Tenant the data resides within - this is a layer of
	// isolation above namespaces.
	Tenant string `json:",omitempty"`
	// Namespace is the Consul Enterprise Namespace the data resides within
	Namespace string `json:",omitempty"`
}

var (
	defaultEnterpriseMeta = &EnterpriseMeta{
		Tenant:    pbtenant.DefaultName,
		Namespace: pbnamespace.DefaultName,
	}

	wildcardEnterpriseMeta = &EnterpriseMeta{
		Namespace: pbnamespace.WildcardName,
	}
)

func (m *EnterpriseMeta) estimateSize() int {
	return len(m.Namespace)
}

func (m *EnterpriseMeta) addToHash(hasher hash.Hash, ignoreDefault bool) {
	tenant := m.TenantOrDefault()
	ns := m.NamespaceOrDefault()

	// In some circumstances we don't want to include the default tenant/namespace
	// in a hash. The one big one is when generating the names of service/check
	// registration files for on-disk persistence
	if !ignoreDefault || tenant != pbtenant.DefaultName {
		hasher.Write([]byte(tenant))
	}
	if !ignoreDefault || ns != pbnamespace.DefaultName {
		hasher.Write([]byte(ns))
	}
}

func (m *EnterpriseMeta) TenantOrDefault() string {
	if m == nil || m.Tenant == "" {
		return pbtenant.DefaultName
	}

	return strings.ToLower(m.Tenant)
}

func (m *EnterpriseMeta) TenantOrEmpty() string {
	if m == nil || m.Tenant == "" {
		return ""
	}

	return strings.ToLower(m.Tenant)
}

func (m *EnterpriseMeta) NamespaceOrDefault() string {
	if m == nil || m.Namespace == "" {
		return pbnamespace.DefaultName
	}

	return strings.ToLower(m.Namespace)
}

func (m *EnterpriseMeta) NamespaceOrEmpty() string {
	if m == nil || m.Namespace == "" {
		return ""
	}

	return strings.ToLower(m.Namespace)
}

func (m *EnterpriseMeta) Merge(other *EnterpriseMeta) {
	if m == nil || other == nil {
		return
	}

	// overwrite the tenant if its empty
	if m.Tenant == "" {
		m.Tenant = other.Tenant
	}
	// overwrite the namespace if its empty
	if m.Namespace == "" {
		m.Namespace = other.Namespace
	}
}

func (m *EnterpriseMeta) MergeNoWildcard(other *EnterpriseMeta) {
	if m == nil || other == nil {
		return
	}

	// overwrite the tenant if its empty and the new tenant isn't the wildcard
	if m.Tenant == "" && other.Tenant != pbtenant.WildcardName {
		m.Tenant = other.Tenant
	}
	// overwrite the namespace if its empty and the new ns isn't the wildcard
	if m.Namespace == "" && other.Namespace != pbnamespace.WildcardName {
		m.Namespace = other.Namespace
	}
}

func (m *EnterpriseMeta) Normalize() {
	if m == nil {
		return
	}

	if m.Tenant == "" {
		m.Tenant = pbtenant.DefaultName
	} else {
		m.Tenant = strings.ToLower(m.Tenant)
	}

	if m.Namespace == "" {
		m.Namespace = pbnamespace.DefaultName
	} else {
		m.Namespace = strings.ToLower(m.Namespace)
	}
}

func (m *EnterpriseMeta) Matches(other *EnterpriseMeta) bool {
	tenant := m.TenantOrDefault()
	ns := m.NamespaceOrDefault()

	otherTenant := other.TenantOrDefault()
	if tenant == otherTenant || tenant == pbtenant.WildcardName || otherTenant == pbtenant.WildcardName {
		otherNS := other.NamespaceOrDefault()
		if ns == otherNS || ns == pbnamespace.WildcardName || otherNS == pbnamespace.WildcardName {
			return true
		}
	}

	return false
}

func (m *EnterpriseMeta) IsSame(other *EnterpriseMeta) bool {
	return m.NamespaceOrDefault() == other.NamespaceOrDefault() && m.TenantOrDefault() == other.TenantOrDefault()
}

func (m *EnterpriseMeta) LessThan(other *EnterpriseMeta) bool {
	if m.TenantOrDefault() != other.TenantOrDefault() {
		return m.TenantOrDefault() < other.TenantOrDefault()
	}
	return m.NamespaceOrDefault() < other.NamespaceOrDefault()
}

func NewEnterpriseMeta(ns string) EnterpriseMeta {
	return EnterpriseMeta{Tenant: pbtenant.DefaultName, Namespace: ns}
}

func NewEnterpriseMetaWithTenant(tenant, ns string) EnterpriseMeta {
	return EnterpriseMeta{Tenant: tenant, Namespace: ns}
}

func ReplicationEnterpriseMeta() *EnterpriseMeta {
	return wildcardEnterpriseMeta
}

func WildcardEnterpriseMeta() *EnterpriseMeta {
	return wildcardEnterpriseMeta
}

func DefaultEnterpriseMeta() *EnterpriseMeta {
	return defaultEnterpriseMeta
}

// FillAuthzContext is used to fill in bits of the ACL AuthorizerContext. This fills in values
// in an existing struct instead of allocating and returning a new one to avoid lots of extra allocations
// during ACL enforcement. It also will be easier to layer these up so that data that needs a Sentinel
// scope can define this Function on the type that embeds the EnterpriseMeta and in that implmentation it
// can ask the embedded EnterpriseMeta to fill in its own bits.
func (m *EnterpriseMeta) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}
	ctx.Namespace = m.NamespaceOrDefault()
}

func (d *DirEntry) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	ctx.Scope = func() map[string]interface{} {
		return sentinel.ScopeKVUpsert(d.Key, d.Value, d.Flags)
	}
	d.EnterpriseMeta.FillAuthzContext(ctx)
}

func (r *RegisterRequest) FillAuthzContext(ctx *acl.AuthorizerContext) {
	node := &api.Node{
		ID:              string(r.ID),
		Node:            r.Node,
		Address:         r.Address,
		Datacenter:      r.Datacenter,
		TaggedAddresses: r.TaggedAddresses,
		Meta:            r.NodeMeta,
	}

	var service *api.AgentService
	if r.Service != nil {
		service = &api.AgentService{
			ID:                r.Service.ID,
			Service:           r.Service.Service,
			Tags:              r.Service.Tags,
			Meta:              r.Service.Meta,
			Address:           r.Service.Address,
			Port:              r.Service.Port,
			EnableTagOverride: r.Service.EnableTagOverride,
			Namespace:         r.NamespaceOrDefault(),
		}

		r.Service.FillAuthzContext(ctx)
	} else if r.Check != nil {
		r.Check.FillAuthzContext(ctx)
	}

	ctx.Scope = func() map[string]interface{} {
		return sentinel.ScopeCatalogUpsert(node, service)
	}
}

// todo(tenants): update for tenants when supporting catalog indexing by tenant
func (r *RegisterRequest) GetEnterpriseMeta() *EnterpriseMeta {
	// service meta takes precedence
	if r.Service != nil && r.Service.EnterpriseMeta.Namespace != "" {
		return &r.Service.EnterpriseMeta
	}

	// then check meta
	if r.Check != nil && r.Check.EnterpriseMeta.Namespace != "" {
		return &r.Check.EnterpriseMeta
	}

	for _, chk := range r.Checks {
		if chk.EnterpriseMeta.Namespace != "" {
			return &chk.EnterpriseMeta
		}
	}

	// then the overall request meta
	if r.EnterpriseMeta.Namespace != "" {
		return &r.EnterpriseMeta
	}

	return defaultEnterpriseMeta
}

func (op *TxnNodeOp) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	node := op.Node

	n := &api.Node{
		Node:            node.Node,
		ID:              string(node.ID),
		Address:         node.Address,
		Datacenter:      node.Datacenter,
		TaggedAddresses: node.TaggedAddresses,
		Meta:            node.Meta,
	}

	ctx.Namespace = pbnamespace.DefaultName

	ctx.Scope = func() map[string]interface{} {
		return sentinel.ScopeCatalogUpsert(n, nil)
	}
}

func (op *TxnServiceOp) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	service := op.Service

	// fill in namespace
	service.FillAuthzContext(ctx)

	// Sentinel doesn't apply to deletes, only creates/updates, so we don't need the scopeFn.
	if op.Verb != api.ServiceDelete && op.Verb != api.ServiceDeleteCAS {
		n := &api.Node{Node: op.Node}
		svc := &api.AgentService{
			ID:                service.ID,
			Service:           service.Service,
			Tags:              service.Tags,
			Meta:              service.Meta,
			Address:           service.Address,
			Port:              service.Port,
			EnableTagOverride: service.EnableTagOverride,
			Namespace:         service.NamespaceOrDefault(),
		}

		ctx.Scope = func() map[string]interface{} {
			return sentinel.ScopeCatalogUpsert(n, svc)
		}
	}
}

func (op *TxnCheckOp) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	// fill in the namespace
	op.Check.FillAuthzContext(ctx)

	// Sentinel doesn't apply to deletes, only creates/updates, so we don't need the scopeFn.
	if op.Verb != api.CheckDelete && op.Verb != api.CheckDeleteCAS {
		n := &api.Node{Node: op.Check.Node}
		svc := &api.AgentService{
			ID:        op.Check.ServiceID,
			Service:   op.Check.ServiceID,
			Tags:      op.Check.ServiceTags,
			Namespace: op.Check.NamespaceOrDefault(),
		}
		ctx.Scope = func() map[string]interface{} {
			return sentinel.ScopeCatalogUpsert(n, svc)
		}
	}
}

func ServiceIDString(id string, entMeta *EnterpriseMeta) string {
	return fmt.Sprintf("%s/%s", entMeta.NamespaceOrDefault(), id)
}

func ParseServiceIDString(input string) (string, *EnterpriseMeta) {
	parts := strings.SplitN(input, "/", 2)
	if len(parts) == 2 {
		return parts[1], &EnterpriseMeta{Namespace: parts[0]}
	}

	return input, DefaultEnterpriseMeta()
}

func (sid ServiceID) String() string {
	return ServiceIDString(sid.ID, &sid.EnterpriseMeta)
}

func ServiceIDFromString(input string) ServiceID {
	id, meta := ParseServiceIDString(input)
	return ServiceID{
		ID:             id,
		EnterpriseMeta: *meta,
	}
}

func ParseServiceNameString(input string) (string, *EnterpriseMeta) {
	return ParseServiceIDString(input)
}

func (n ServiceName) String() string {
	return ServiceIDString(n.Name, &n.EnterpriseMeta)
}

func ServiceNameFromString(input string) ServiceName {
	name, meta := ParseServiceNameString(input)
	return ServiceName{
		Name:           name,
		EnterpriseMeta: *meta,
	}
}

func (cid CheckID) String() string {
	return fmt.Sprintf("%s/%s", cid.NamespaceOrDefault(), cid.ID)
}

func (hc *HealthCheck) Validate() error {
	if hc.ServiceID == "" && hc.ServiceName == "" && hc.EnterpriseMeta.NamespaceOrDefault() != pbnamespace.DefaultName {
		return fmt.Errorf("Node level check cannot be defined in a non-default namespace")
	}
	return nil
}

func (t *Intention) HasWildcardSource() bool {
	return t.SourceName == WildcardSpecifier && t.SourceNS == WildcardSpecifier
}

func (t *Intention) HasWildcardDestination() bool {
	return t.DestinationName == WildcardSpecifier && t.DestinationNS == WildcardSpecifier
}

func enterpriseRequestType(m MessageType) (string, bool) {
	s, ok := requestTypeEnterpriseStrings[m]
	return s, ok
}

// ValidateNamespaceMetadata validates a set of key/value pairs from the agent
// config for use on a Namespace.
func ValidateNamespaceMetadata(meta map[string]string, allowConsulPrefix bool) error {
	return validateMetadata(meta, allowConsulPrefix, nil)
}
