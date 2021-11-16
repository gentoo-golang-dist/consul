//go:build consulent
// +build consulent

package acl

// NamespaceRead checks for permission to read a Namespace
func (c *ChainedAuthorizer) NamespaceRead(ns string, entCtx *AuthorizerContext) EnforcementDecision {
	return c.executeChain(func(authz Authorizer) EnforcementDecision {
		return authz.NamespaceRead(ns, entCtx)
	})
}

// NamespaceWrite checks for permission to manage Namespaces
func (c *ChainedAuthorizer) NamespaceWrite(ns string, entCtx *AuthorizerContext) EnforcementDecision {
	return c.executeChain(func(authz Authorizer) EnforcementDecision {
		return authz.NamespaceWrite(ns, entCtx)
	})
}
