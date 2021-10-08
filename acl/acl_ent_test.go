//go:build consulent
// +build consulent

package acl

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func checkAllowNamespaceRead(t *testing.T, authz Authorizer, ns string, entCtx *AuthorizerContext) {
	require.Equal(t, Allow, authz.NamespaceRead(ns, entCtx))
}

func checkAllowNamespaceWrite(t *testing.T, authz Authorizer, ns string, entCtx *AuthorizerContext) {
	require.Equal(t, Allow, authz.NamespaceWrite(ns, entCtx))
}

func checkDenyNamespaceRead(t *testing.T, authz Authorizer, ns string, entCtx *AuthorizerContext) {
	require.Equal(t, Deny, authz.NamespaceRead(ns, entCtx))
}

func checkDenyNamespaceWrite(t *testing.T, authz Authorizer, ns string, entCtx *AuthorizerContext) {
	require.Equal(t, Deny, authz.NamespaceWrite(ns, entCtx))
}

func checkDefaultNamespaceRead(t *testing.T, authz Authorizer, ns string, entCtx *AuthorizerContext) {
	require.Equal(t, Default, authz.NamespaceRead(ns, entCtx))
}

func checkDefaultNamespaceWrite(t *testing.T, authz Authorizer, ns string, entCtx *AuthorizerContext) {
	require.Equal(t, Default, authz.NamespaceWrite(ns, entCtx))
}

func TestACL_ReadAll_Enterprise(t *testing.T) {
	type testcase struct {
		name       string
		rules      string
		check      func(t *testing.T, authz Authorizer, prefix string, entCtx *AuthorizerContext)
		checkAllNS func(t *testing.T, authz Authorizer, prefix string, entCtx *AuthorizerContext)
	}

	tests := []testcase{
		{
			name:       "node:bar:read",
			rules:      `node "bar" { policy = "read" }`,
			check:      checkDenyNodeReadAll,
			checkAllNS: checkDenyNodeReadAll,
		},
		{
			name:       "node:bar:write",
			rules:      `node "bar" { policy = "write" }`,
			check:      checkDenyNodeReadAll,
			checkAllNS: checkDenyNodeReadAll,
		},
		{
			name:       "node:*:read",
			rules:      `node_prefix "" { policy = "read" }`,
			check:      checkAllowNodeReadAll,
			checkAllNS: checkDenyNodeReadAll,
		},
		{
			name:       "node:*:write",
			rules:      `node_prefix "" { policy = "write" }`,
			check:      checkAllowNodeReadAll,
			checkAllNS: checkDenyNodeReadAll,
		},
		{
			name:       "namespace:* node:bar:read",
			rules:      `namespace_prefix "" { node "bar" { policy = "read" } }`,
			check:      checkDenyNodeReadAll,
			checkAllNS: checkDenyNodeReadAll,
		},
		{
			name:       "namespace:* node:*:read",
			rules:      `namespace_prefix "" { node_prefix "" { policy = "read" } }`,
			check:      checkAllowNodeReadAll,
			checkAllNS: checkAllowNodeReadAll,
		},
		{
			name:       "service:bar:read",
			rules:      `service "bar" { policy = "read" }`,
			check:      checkDenyServiceReadAll,
			checkAllNS: checkDenyServiceReadAll,
		},
		{
			name:       "service:bar:write",
			rules:      `service "bar" { policy = "write" }`,
			check:      checkDenyServiceReadAll,
			checkAllNS: checkDenyServiceReadAll,
		},
		{
			name:       "service:*:read",
			rules:      `service_prefix "" { policy = "read" }`,
			check:      checkAllowServiceReadAll,
			checkAllNS: checkDenyServiceReadAll,
		},
		{
			name:       "service:*:write",
			rules:      `service_prefix "" { policy = "write" }`,
			check:      checkAllowServiceReadAll,
			checkAllNS: checkDenyServiceReadAll,
		},
		{
			name:       "namespace:* service:bar:read",
			rules:      `namespace_prefix "" { service "bar" { policy = "read" } }`,
			check:      checkDenyServiceReadAll,
			checkAllNS: checkDenyServiceReadAll,
		},
		{
			name:       "namespace:* service:*:read",
			rules:      `namespace_prefix "" { service_prefix "" { policy = "read" } }`,
			check:      checkAllowServiceReadAll,
			checkAllNS: checkAllowServiceReadAll,
		},
	}

	run := func(t *testing.T, rules string, defaultPolicy Authorizer, check, checkAllNS func(t *testing.T, authz Authorizer, prefix string, entCtx *AuthorizerContext)) {
		policy, err := NewPolicyFromSource("", 0, rules, SyntaxCurrent, nil, nil)
		require.NoError(t, err)

		acl, err := NewPolicyAuthorizerWithDefaults(defaultPolicy, []*Policy{policy}, nil)
		require.NoError(t, err)

		t.Run("default namespace", func(t *testing.T) {
			check(t, acl, "", nil)
		})
		t.Run("all namespaces", func(t *testing.T) {
			authzContext := AuthorizerContext{
				Namespace: WildcardName,
			}
			checkAllNS(t, acl, "", &authzContext)
		})
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Run("default deny", func(t *testing.T) {
				run(t, tc.rules, DenyAll(), tc.check, tc.checkAllNS)
			})
			t.Run("default allow", func(t *testing.T) {
				run(t, tc.rules, AllowAll(), checkAllowNodeReadAll, checkAllowNodeReadAll)
			})
		})
	}
}

func TestACLPolicyNamespaceManagement_AllNamespaceAccess(t *testing.T) {
	// TODO:
}
