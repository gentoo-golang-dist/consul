// +build consulent

package consul

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/stretchr/testify/require"
)

func testIdentityForTokenEnterprise(token string) (bool, structs.ACLIdentity, error) {
	switch token {
	case "foo-token":
		return true, &structs.ACLToken{
			AccessorID: "a3b5ae84-708f-4502-b7d5-49914b73ea70",
			SecretID:   "foo-token",
			Policies: []structs.ACLTokenPolicyLink{
				structs.ACLTokenPolicyLink{
					ID: "foo-policy",
				},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}, nil
	case "bar-token":
		return true, &structs.ACLToken{
			AccessorID: "9beeb445-b6d2-4da5-9f80-05f33908fd2e",
			SecretID:   "bar-token",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				&structs.ACLServiceIdentity{
					ServiceName: "bar",
				},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
		}, nil
	case "baz-token":
		return true, &structs.ACLToken{
			AccessorID: "ed0d35a3-b8cb-4e20-bc96-d6051314a32a",
			SecretID:   "baz-token",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				&structs.ACLServiceIdentity{
					ServiceName: "baz",
				},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "baz"},
		}, nil
	case "bazrole-token":
		return true, &structs.ACLToken{
			AccessorID: "8b750e6f-c566-476a-a7c9-6ebcd8b59e6e",
			SecretID:   "bazrole-token",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				&structs.ACLServiceIdentity{
					ServiceName: "bazrole",
				},
			},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bazrole"},
		}, nil
	default:
		return true, nil, acl.ErrNotFound
	}
}

func testPolicyForIDEnterprise(policyID string) (bool, *structs.ACLPolicy, error) {
	switch policyID {
	case "foo-policy":
		return true, &structs.ACLPolicy{
			ID:             "foo-policy",
			Name:           "foo-policy",
			Description:    "foo-policy",
			Rules:          `key_prefix "foo" { policy = "write" }`,
			Syntax:         acl.SyntaxCurrent,
			RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}, nil
	case "ns-discovery-policy":
		return true, &structs.ACLPolicy{
			ID:          "ns-baz-policy",
			Name:        "ns-baz-policy",
			Description: "ns-baz-policy",
			Rules:       `namespace_prefix "" {node_prefix "" { policy = "read" } service_prefix "" { policy = "read" }}`,
			Syntax:      acl.SyntaxCurrent,
			RaftIndex:   structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
		}, nil
	default:
		return true, nil, acl.ErrNotFound
	}
}

func testRoleForIDEnterprise(roleID string) (bool, *structs.ACLRole, error) {
	switch roleID {
	case "ns-discovery-role":
		return true, &structs.ACLRole{
			ID:          "ns-discovery-role",
			Name:        "ns-discovery-role",
			Description: "ns-discovery-role",
			Policies: []structs.ACLRolePolicyLink{
				structs.ACLRolePolicyLink{
					ID: "ns-discovery-policy",
				},
			},
			RaftIndex: structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
		}, nil
	default:
		return true, nil, acl.ErrNotFound
	}
}

type EnterpriseACLResolverTestDelegate struct {
	localNamespaces    bool
	namespaceCached    bool
	namespaceResolveFn func(*agentpb.NamespaceReadRequest, *agentpb.NamespaceResponse) error
}

func testNamespaceForName(name string) (bool, *agentpb.Namespace, error) {
	switch name {
	// normal namespace with no ACL policies
	case "foo":
		return true, &agentpb.Namespace{
			Name:        "foo",
			CreateIndex: 1,
			ModifyIndex: 2,
		}, nil
	// present but deleted
	case "bar":
		// it's the delegate's responsibility to translate the deleted namespaces
		// into a not found error
		return true, nil, acl.ErrNotFound
	// has policy defaults
	case "baz":
		return true, &agentpb.Namespace{
			Name: "baz",
			ACLs: &agentpb.NamespaceACLConfig{
				PolicyDefaults: []agentpb.ACLLink{
					agentpb.ACLLink{
						ID: "ns-discovery-policy",
					},
				},
			},
			CreateIndex: 1,
			ModifyIndex: 2,
		}, nil
	case "bazrole":
		return true, &agentpb.Namespace{
			Name: "baz",
			ACLs: &agentpb.NamespaceACLConfig{
				RoleDefaults: []agentpb.ACLLink{
					agentpb.ACLLink{
						ID: "ns-discovery-role",
					},
				},
			},
			CreateIndex: 1,
			ModifyIndex: 2,
		}, nil
	default:
		return true, nil, acl.ErrNotFound
	}
}

func (d *EnterpriseACLResolverTestDelegate) ResolveEnterpriseNamespace(name string) (bool, *agentpb.Namespace, error) {
	if !d.localNamespaces {
		return false, nil, nil
	}

	return testNamespaceForName(name)
}

func (_ *EnterpriseACLResolverTestDelegate) DatacenterSupportsNamespaces() bool {
	return true
}

func (d *EnterpriseACLResolverTestDelegate) RPC(method string, args interface{}, reply interface{}) (bool, error) {
	switch method {
	case "Namespace.Read":
		if d.namespaceResolveFn != nil {
			return true, d.namespaceResolveFn(args.(*agentpb.NamespaceReadRequest), reply.(*agentpb.NamespaceResponse))
		}
		// unlike the OSS ones we have to have some default implementation here so that the general/oss tests can run
		// with an enterprise build
		resp := reply.(*agentpb.NamespaceResponse)
		req := args.(*agentpb.NamespaceReadRequest)
		if req.Name == agentpb.NamespaceDefaultName {
			resp.Namespace = &agentpb.Namespace{
				Name: agentpb.NamespaceDefaultName,
			}
		} else {
			resp.Namespace = nil
		}
		resp.Index = 1
		return true, nil
	}
	return false, nil
}

func (d *EnterpriseACLResolverTestDelegate) Reset() {
	d.namespaceCached = false
}

func (d *EnterpriseACLResolverTestDelegate) defaultNamespaceReadFn(errAfterCached error) func(args *agentpb.NamespaceReadRequest, reply *agentpb.NamespaceResponse) error {
	return func(args *agentpb.NamespaceReadRequest, reply *agentpb.NamespaceResponse) error {
		if !d.namespaceCached {
			err := d.plainNamespaceReadFn(args, reply)
			d.namespaceCached = true
			return err
		}
		return errAfterCached
	}
}

func (d *EnterpriseACLResolverTestDelegate) plainNamespaceReadFn(args *agentpb.NamespaceReadRequest, reply *agentpb.NamespaceResponse) error {
	_, ns, err := testNamespaceForName(args.Name)
	if ns != nil {
		reply.Namespace = ns
	}
	return err
}

func TestACLResolver_Enterprise_LocalNamespaces(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	delegate := &ACLResolverTestDelegate{
		enabled:                           true,
		datacenter:                        "dc1",
		legacy:                            false,
		localTokens:                       true,
		localPolicies:                     true,
		localRoles:                        true,
		EnterpriseACLResolverTestDelegate: EnterpriseACLResolverTestDelegate{localNamespaces: true},
	}

	testACLResolver_enterprise_variousTokens(t, delegate)
}

func TestACLResolver_Enterprise_RemoteNamespaces(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	delegate := &ACLResolverTestDelegate{
		enabled:       true,
		datacenter:    "dc1",
		legacy:        false,
		localTokens:   true,
		localPolicies: true,
		localRoles:    true,
		EnterpriseACLResolverTestDelegate: EnterpriseACLResolverTestDelegate{
			localNamespaces: false,
		},
	}
	delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.EnterpriseACLResolverTestDelegate.plainNamespaceReadFn

	testACLResolver_enterprise_variousTokens(t, delegate)
}

func testACLResolver_enterprise_variousTokens(t *testing.T, delegate *ACLResolverTestDelegate) {
	t.Helper()

	r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
		config.Config.ACLTokenTTL = 600 * time.Second
		config.Config.ACLPolicyTTL = 30 * time.Millisecond
		config.Config.ACLRoleTTL = 30 * time.Millisecond
		config.Config.ACLDownPolicy = "extend-cache"
	})

	reset := func() {
		// prevent subtest bleedover
		r.cache.Purge()
		delegate.Reset()
		delegate.EnterpriseACLResolverTestDelegate.Reset()
	}

	runTwiceAndReset := func(name string, f func(t *testing.T)) {
		t.Helper()
		defer reset() // reset the stateful resolve AND blow away the cache

		t.Run(name+" (no-cache)", f)
		delegate.Reset() // allow the stateful resolve functions to reset
		t.Run(name+" (cached)", f)
	}

	runTwiceAndReset("Deleted Namespace", func(t *testing.T) {
		authz, err := r.ResolveToken("bar-token")
		require.Nil(t, authz)
		require.Error(t, err)
		require.True(t, acl.IsErrNotFound(err))
	})

	runTwiceAndReset("No Default ACLs", func(t *testing.T) {
		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))
		require.Equal(t, acl.Deny, authz.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "bar"}))
	})

	runTwiceAndReset("Default Policy", func(t *testing.T) {
		authz, err := r.ResolveToken("baz-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.NodeRead("node", &acl.EnterpriseAuthorizerContext{Namespace: "fake"}))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))
		require.Equal(t, acl.Allow, authz.NodeRead("node", &acl.EnterpriseAuthorizerContext{Namespace: "baz"}))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))
		require.Equal(t, acl.Deny, authz.KeyRead("key", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))
	})

	runTwiceAndReset("Default Role", func(t *testing.T) {
		authz, err := r.ResolveToken("bazrole-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.NodeRead("node", &acl.EnterpriseAuthorizerContext{Namespace: "fake"}))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))
		require.Equal(t, acl.Allow, authz.NodeRead("node", &acl.EnterpriseAuthorizerContext{Namespace: "bazrole"}))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))
		require.Equal(t, acl.Deny, authz.KeyRead("key", &acl.EnterpriseAuthorizerContext{Namespace: "bazrole"}))
	})
}

func TestACLResolver_Enterprise_DownPolicy(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	requireIdentityCached := func(t *testing.T, r *ACLResolver, token string, present bool, msg string) {
		t.Helper()

		cacheVal := r.cache.GetIdentity(token)
		require.NotNil(t, cacheVal)
		if present {
			require.NotNil(t, cacheVal.Identity, msg)
		} else {
			require.Nil(t, cacheVal.Identity, msg)
		}
	}

	t.Run("Deny", func(t *testing.T) {
		t.Parallel()

		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
			EnterpriseACLResolverTestDelegate: EnterpriseACLResolverTestDelegate{
				localNamespaces: false,
				namespaceResolveFn: func(*agentpb.NamespaceReadRequest, *agentpb.NamespaceResponse) error {
					return errRPC
				},
			},
		}

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "deny"
			config.EnterpriseConfig = &acl.EnterpriseACLConfig{DefaultNamespaceName: "default"}
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, authz, acl.DenyAll())

		requireIdentityCached(t, r, "namespace:foo", false, "not present")
	})

	t.Run("Allow", func(t *testing.T) {
		t.Parallel()

		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
			EnterpriseACLResolverTestDelegate: EnterpriseACLResolverTestDelegate{
				localNamespaces: false,
				namespaceResolveFn: func(*agentpb.NamespaceReadRequest, *agentpb.NamespaceResponse) error {
					return errRPC
				},
			},
		}

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "allow"
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, authz, acl.AllowAll())

		requireIdentityCached(t, r, "namespace:foo", false, "not present")
	})

	t.Run("Expired-Namespace", func(t *testing.T) {
		t.Parallel()

		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(errRPC)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "deny"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		requireIdentityCached(t, r, "namespace:foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz2)
		require.NotEqual(t, authz, authz2)
		require.Equal(t, acl.Deny, authz2.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		requireIdentityCached(t, r, "namespace:foo", false, "not present")
	})

	t.Run("Expired-Namespace", func(t *testing.T) {
		t.Parallel()

		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(errRPC)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "deny"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		requireIdentityCached(t, r, "namespace:foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz2)
		require.NotEqual(t, authz, authz2)
		require.Equal(t, acl.Deny, authz2.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		requireIdentityCached(t, r, "namespace:foo", false, "not present")
	})

	t.Run("Extend-Cache-Namespace", func(t *testing.T) {
		t.Parallel()

		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(errRPC)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "extend-cache"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		requireIdentityCached(t, r, "namespace:foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		verifyAuthorizerChain(t, authz, authz2)
		require.Equal(t, acl.Allow, authz2.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		requireIdentityCached(t, r, "namespace:foo", true, "not present")
	})

	t.Run("Async-Cache-Namespace", func(t *testing.T) {
		t.Parallel()

		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(nil)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "async-cache"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		requireIdentityCached(t, r, "namespace:foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		verifyAuthorizerChain(t, authz, authz2)
		require.Equal(t, acl.Allow, authz2.KeyWrite("foo/bar", &acl.EnterpriseAuthorizerContext{Namespace: "foo"}))

		retry.Run(t, func(t *retry.R) {
			authz3, err := r.ResolveToken("foo-token")
			require.Error(t, err)
			require.Equal(t, NamespaceNotFoundError{Name: "foo"}, err)
			require.Nil(t, authz3)
		})

		requireIdentityCached(t, r, "namespace:foo", false, "not present")
	})
}
