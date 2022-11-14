//go:build consulent
// +build consulent

package acl

import "github.com/hashicorp/consul/sentinel"

const (
	ResourceNamespace Resource = "namespace"
)

// AuthorizerContext contains extra information that can be
// used in the determination of an ACL enforcement decision.
type AuthorizerContext struct {
	// Peer is the name of the peer that the resource was imported from.
	// OSS and Enterprise.
	Peer string

	// Scope is a Sentinel-specific scope (Enterprise)
	Scope sentinel.ScopeFn

	// Namespace is the namespace of the requested resource (Enterprise).
	Namespace string

	// Partition is the partition of the requested resource (Enterprise).
	Partition string
}

func (c *AuthorizerContext) PeerOrEmpty() string {
	if c == nil {
		return ""
	}
	return c.Peer
}

// enterpriseAuthorizer contains the extra enforcement methods
// that an Authorizer must implement for Consul Enterprise specific
// features.
type enterpriseAuthorizer interface {
	NamespaceRead(string, *AuthorizerContext) EnforcementDecision
	NamespaceWrite(string, *AuthorizerContext) EnforcementDecision
}

func enforceEnterprise(authz Authorizer, rsc Resource, segment string, access string, ctx *AuthorizerContext) (bool, EnforcementDecision, error) {
	switch rsc {
	case ResourceNamespace:
		switch access {
		case "read":
			return true, authz.NamespaceRead(segment, ctx), nil
		case "write":
			return true, authz.NamespaceWrite(segment, ctx), nil
		}
	}

	return false, Deny, nil
}

// NamespaceReadAllowed checks for permission to create or update (register) a
// given namespace.
func (a AllowAuthorizer) NamespaceReadAllowed(name string, ctx *AuthorizerContext) error {
	if a.Authorizer.NamespaceRead(name, ctx) != Allow {
		return PermissionDeniedByACL(a, ctx, ResourceNamespace, AccessRead, name)
	}
	return nil
}

// NamespaceWriteAllowed checks for permission to create or update (register) a
// given namespace.
func (a AllowAuthorizer) NamespaceWriteAllowed(name string, ctx *AuthorizerContext) error {
	if a.Authorizer.NamespaceWrite(name, ctx) != Allow {
		return PermissionDeniedByACL(a, ctx, ResourceNamespace, AccessWrite, name)
	}
	return nil
}
