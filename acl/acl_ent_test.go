// +build consulent

package acl

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func checkAllowNamespaceRead(t *testing.T, authz Authorizer, ns string, entCtx *EnterpriseAuthorizerContext) {
	require.Equal(t, Allow, authz.NamespaceRead(ns, entCtx))
}

func checkAllowNamespaceWrite(t *testing.T, authz Authorizer, ns string, entCtx *EnterpriseAuthorizerContext) {
	require.Equal(t, Allow, authz.NamespaceWrite(ns, entCtx))
}

func checkDenyNamespaceRead(t *testing.T, authz Authorizer, ns string, entCtx *EnterpriseAuthorizerContext) {
	require.Equal(t, Deny, authz.NamespaceRead(ns, entCtx))
}

func checkDenyNamespaceWrite(t *testing.T, authz Authorizer, ns string, entCtx *EnterpriseAuthorizerContext) {
	require.Equal(t, Deny, authz.NamespaceWrite(ns, entCtx))
}

func checkDefaultNamespaceRead(t *testing.T, authz Authorizer, ns string, entCtx *EnterpriseAuthorizerContext) {
	require.Equal(t, Default, authz.NamespaceRead(ns, entCtx))
}

func checkDefaultNamespaceWrite(t *testing.T, authz Authorizer, ns string, entCtx *EnterpriseAuthorizerContext) {
	require.Equal(t, Default, authz.NamespaceWrite(ns, entCtx))
}
