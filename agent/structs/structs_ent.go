// +build consulent

package structs

import (
	"hash"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/sentinel"
)

// Enterprise-only
const (
	LicenseRequestType                 MessageType = 64
	NamespaceWriteRequestType                      = 65
	NamespaceDeleteRequestType                     = 66
	NamespaceDeletionStatusRequestType             = 67
)

// EnterpriseMeta contains common Consul Enterprise specific metadata
// about data stored in in Raft/FSM
//
// NOTES:
// * We rely on this struct being "comparable" in the agent/local state
//   Basically its used as a part of a struct that is used as a map key
//   and we do equality operations on it with ==. The compiler SHOULD
//   complain if incompatible fields are added but if it does, this is why.
type EnterpriseMeta struct {
	// Namespace is the Consul Enterprise Namespace the data resides within
	Namespace string `json:",omitempty"`
}

var (
	defaultEnterpriseMeta = &EnterpriseMeta{
		Namespace: agentpb.NamespaceDefaultName,
	}

	wildcardEnterpriseMeta = &EnterpriseMeta{
		Namespace: agentpb.NamespaceWildcardName,
	}
)

func (m *EnterpriseMeta) estimateSize() int {
	return len(m.Namespace)
}

func (m *EnterpriseMeta) addToHash(hasher hash.Hash, ignoreDefault bool) {
	ns := m.NamespaceOrDefault()

	// In some circumstances we don't want to include the default namespace
	// in a hash. The one big one is when generating the names of service/check
	// registration files for on-disk persistence
	if !ignoreDefault || ns != agentpb.NamespaceDefaultName {
		hasher.Write([]byte(ns))
	}
}

func (m *EnterpriseMeta) NamespaceOrDefault() string {
	if m == nil || m.Namespace == "" {
		return agentpb.NamespaceDefaultName
	}

	return strings.ToLower(m.Namespace)
}

func (m *EnterpriseMeta) Normalize() {
	if m == nil {
		return
	}

	if m.Namespace == "" {
		m.Namespace = agentpb.NamespaceDefaultName
	} else {
		m.Namespace = strings.ToLower(m.Namespace)
	}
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

// FillAuthzContext is used to fill in bits of the ACL EnterpriseAuthorizerContext. This fills in values
// in an existing struct instead of allocating and returning a new one to avoid lots of extra allocations
// during ACL enforcement. It also will be easier to layer these up so that data that needs a Sentinel
// scope can define this Function on the type that embeds the EnterpriseMeta and in that implmentation it
// can ask the embedded EnterpriseMeta to fill in its own bits.
func (m *EnterpriseMeta) FillAuthzContext(ctx *acl.EnterpriseAuthorizerContext) {
	if m != nil {
		ctx.Namespace = strings.ToLower(m.Namespace)
	}
}

func (d *DirEntry) FillAuthzContext(ctx *acl.EnterpriseAuthorizerContext) {
	if ctx == nil {
		return
	}

	ctx.Scope = func() map[string]interface{} {
		return sentinel.ScopeKVUpsert(d.Key, d.Value, d.Flags)
	}
	d.EnterpriseMeta.FillAuthzContext(ctx)
}
