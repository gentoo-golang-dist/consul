//go:build consulent
// +build consulent

package structs

import (
	"math/rand"
	"reflect"
	"testing"

	"github.com/mitchellh/copystructure"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/lib"
)

func TestInternalOIDCAuthMethods_Sort(t *testing.T) {
	lib.SeedMathRand()

	type TYPE = InternalOIDCAuthMethod

	NEW := func(name, namespace string) *InternalOIDCAuthMethod {
		return &InternalOIDCAuthMethod{
			Name:           name,
			EnterpriseMeta: EnterpriseMeta{Namespace: namespace},
		}
	}

	cases := map[string][]*TYPE{
		"empty": {},
		"one": {
			NEW("aaa", "foo"),
		},
		"two implicit defaults": {
			NEW("aaa", ""),
			NEW("bbb", ""),
		},
		"two explicit defaults": {
			NEW("aaa", "default"),
			NEW("bbb", "default"),
		},
		"one implicit one explicit default (1)": {
			NEW("aaa", "default"),
			NEW("bbb", ""),
		},
		"one implicit one explicit default (2)": {
			NEW("aaa", ""),
			NEW("bbb", "default"),
		},
		"same name, different leaf namespaces": {
			NEW("aaa", "bar"),
			NEW("aaa", "foo"),
		},
		"same name, different leaf namespaces, default first": {
			NEW("aaa", "default"),
			NEW("aaa", "alpha"),
		},
		"mix": {
			NEW("aaa", "default"),
			NEW("bbb", "default"),
			NEW("bbb", "beta"),
			NEW("aaa", "gamma"),
		},
	}

	for name, methods := range cases {
		methods := methods
		t.Run(name, func(t *testing.T) {
			// Duplicate the results. Assume that the user already sorted the
			// inputs.
			raw, err := copystructure.Copy(methods)
			require.NoError(t, err)
			expect := raw.([]*TYPE)

			if len(methods) > 1 {
				// Shuffle the inputs to generate the unsorted input.
				for {
					rand.Shuffle(len(methods), func(i, j int) {
						methods[i], methods[j] = methods[j], methods[i]
					})
					if !reflect.DeepEqual(methods, expect) {
						break
					}
				}
			}

			InternalOIDCAuthMethods(methods).Sort()

			require.Equal(t, expect, methods)
		})
	}
}

func TestACLPolicyNamespaceManagement_AllNamespaceAccess(t *testing.T) {
	// TODO: can we find a way to iterate all namespaced resources so that
	// this test fails when new resources are added?

	rules := ACLPolicyNamespaceManagement
	entMeta := acl.EnterprisePolicyMeta{Partition: "ap1", Namespace: "ns1"}
	policy, err := acl.NewPolicyFromSource("", 0, rules, acl.SyntaxCurrent, nil, &entMeta)
	require.NoError(t, err)

	authz, err := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{policy}, nil)
	require.NoError(t, err)

	authCtx := &acl.AuthorizerContext{Partition: "ap1", Namespace: "ns1"}
	assert.Equal(t, acl.Allow, authz.ACLWrite(authCtx))
	assert.Equal(t, acl.Allow, authz.ServiceWrite("some-service", authCtx))
	assert.Equal(t, acl.Allow, authz.NamespaceWrite("ns1", authCtx))
}
