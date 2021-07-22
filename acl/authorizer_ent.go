// +build consulent

package acl

import "github.com/hashicorp/consul/sentinel"

const (
	ResourceNamespace Resource = "namespace"
)

// AuthorizerContext contains extra information that can be
// used in the determination of an ACL enforcement decision but
// specific to Consul Enterprise features
type AuthorizerContext struct {
	Scope     sentinel.ScopeFn
	Namespace string
	// TODO(partitions): actually use this field for something
	Partition string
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
