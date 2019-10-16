// +build consulent

package acl

import "github.com/hashicorp/consul/sentinel"

// EnterpriseAuthorizerContext contains extra information that can be
// used in the determination of an ACL enforcement decision but
// specific to Consul Enterprise features
type EnterpriseAuthorizerContext struct {
	Scope     sentinel.ScopeFn
	Namespace string
}

// EnterpriseAuthorizer contains the extra enforcement methods
// that an Authorizer must implement for Consul Enterprise specific
// features.
type EnterpriseAuthorizer interface {
	NamespaceRead(string, *EnterpriseAuthorizerContext) EnforcementDecision
	NamespaceWrite(string, *EnterpriseAuthorizerContext) EnforcementDecision
}
