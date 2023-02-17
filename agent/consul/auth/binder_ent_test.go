//go:build consulent
// +build consulent

package auth

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

func TestBinder_EnterpriseMeta(t *testing.T) {
	t.Run("validator populated enterprise meta", func(t *testing.T) {
		authMethod := &structs.ACLAuthMethod{
			EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
		}

		identity := &authmethod.Identity{
			EnterpriseMeta: &acl.EnterpriseMeta{
				Partition: "non-default-partition",
				Namespace: "k8s-mapped-namespace",
			},
		}

		store := testStateStore(t)
		binder := &Binder{store: store}

		// Expect the validator-populated namespace to be honored, but the partition
		// to be overridden with the auth method's partition.
		result, err := binder.Bind(authMethod, identity)
		require.NoError(t, err)
		require.Equal(t, authMethod.Partition, result.EnterpriseMeta.Partition)
		require.Equal(t, "k8s-mapped-namespace", result.EnterpriseMeta.Namespace)
	})

	t.Run("auth method in non-default namespace", func(t *testing.T) {
		authMethod := &structs.ACLAuthMethod{
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "non-default-namespace",
			},
		}

		identity := &authmethod.Identity{
			EnterpriseMeta: &acl.EnterpriseMeta{
				Namespace: "different-namespace",
			},
		}

		store := testStateStore(t)
		binder := &Binder{store: store}

		// Expect the auth method's namespace to be honored, and the validator
		// populated namespace to be ignored.
		result, err := binder.Bind(authMethod, identity)
		require.NoError(t, err)
		require.Equal(t, "non-default-namespace", result.EnterpriseMeta.Namespace)
	})

	t.Run("auth method namespace rules - success", func(t *testing.T) {
		authMethod := &structs.ACLAuthMethod{
			EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
		}
		authMethod.NamespaceRules = []*structs.ACLAuthMethodNamespaceRule{
			{
				Selector:      "role==support",
				BindNamespace: "support",
			},
			{
				Selector:      "role==engineer",
				BindNamespace: "eng-${editor}",
			},
			{
				Selector:      "geo==emea",
				BindNamespace: "emea-${country}",
			},
		}

		identity := &authmethod.Identity{
			SelectableFields: map[string]string{
				"role": "engineer",
				"geo":  "emea",
			},
			ProjectedVars: map[string]string{
				"editor":  "vim",
				"country": "uk",
			},
		}

		store := testStateStore(t)
		binder := &Binder{store: store}

		// Expect the first matching rule to have been applied.
		result, err := binder.Bind(authMethod, identity)
		require.NoError(t, err)
		require.Equal(t, "eng-vim", result.EnterpriseMeta.Namespace)
	})

	t.Run("auth method namespace rules - validation", func(t *testing.T) {
		authMethod := &structs.ACLAuthMethod{
			EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
		}
		authMethod.NamespaceRules = []*structs.ACLAuthMethodNamespaceRule{
			{
				Selector:      "",
				BindNamespace: "${role}",
			},
		}

		identity := &authmethod.Identity{
			ProjectedVars: map[string]string{
				"role": "INVALID!",
			},
		}

		store := testStateStore(t)
		binder := &Binder{store: store}

		_, err := binder.Bind(authMethod, identity)
		require.Error(t, err)
		require.Contains(t, err.Error(), `computed bind namespace from rule "${role}" is invalid`)
	})
}

func TestBinder_Roles_EnterpriseMeta(t *testing.T) {
	store := testStateStore(t)
	binder := &Binder{store: store}

	namespace := &pbnamespace.Namespace{
		Name: "some-namespace",
	}
	require.NoError(t, store.NamespaceWrite(0, namespace, true))

	authMethod := &structs.ACLAuthMethod{
		Name: "test-auth-method",
		Type: "testing",
	}
	authMethod.NamespaceRules = []*structs.ACLAuthMethodNamespaceRule{
		{
			Selector:      "",
			BindNamespace: namespace.Name,
		},
	}
	require.NoError(t, store.ACLAuthMethodSet(0, authMethod))

	targetRole := &structs.ACLRole{
		ID:   generateID(t),
		Name: "target-role",
		EnterpriseMeta: acl.EnterpriseMeta{
			Namespace: namespace.Name,
		},
	}
	require.NoError(t, store.ACLRoleSet(0, targetRole))

	bindingRules := structs.ACLBindingRules{
		{
			ID:         generateID(t),
			Selector:   "",
			BindType:   structs.BindingRuleBindTypeRole,
			BindName:   targetRole.Name,
			AuthMethod: authMethod.Name,
		},
	}
	require.NoError(t, store.ACLBindingRuleBatchSet(0, bindingRules))

	result, err := binder.Bind(authMethod, &authmethod.Identity{})
	require.NoError(t, err)
	require.Equal(t, []structs.ACLTokenRoleLink{
		{ID: targetRole.ID},
	}, result.Roles)
}
