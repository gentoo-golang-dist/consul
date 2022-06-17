//go:build consulent
// +build consulent

package consul

import (
	"bytes"
	"fmt"
	"html/template"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/acl/resolver"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/token"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func authContext(partition, namespace string) *acl.AuthorizerContext {
	return &acl.AuthorizerContext{Partition: partition, Namespace: namespace}
}

type EnterpriseACLResolverTestDelegate struct {
	localNamespaces    bool
	namespaceCached    bool
	namespaceResolveFn func(*pbnamespace.NamespaceReadRequest, *pbnamespace.NamespaceResponse) error

	// testNamespaces is used by plainNamespaceReadFn if not nil
	testNamespaces map[acl.EnterpriseMeta]*pbnamespace.Namespace
}

func (d *EnterpriseACLResolverTestDelegate) UseTestLocalData(data []interface{}) {
	d.testNamespaces = make(map[acl.EnterpriseMeta]*pbnamespace.Namespace)

	insertedDoubleDefault := false
	for _, item := range data {
		switch x := item.(type) {
		case *pbnamespace.Namespace:
			em := acl.NewEnterpriseMetaWithPartition(x.Partition, x.Name)
			em.Normalize()
			d.testNamespaces[em] = x
			if em.PartitionOrDefault() == pbpartition.DefaultName &&
				em.NamespaceOrDefault() == pbnamespace.DefaultName {
				insertedDoubleDefault = true
			}
		case string:
			parts := strings.SplitN(x, ":", 3)
			switch parts[0] {
			case "namespace-not-found":
				em := acl.NewEnterpriseMetaWithPartition(parts[1], parts[2])
				em.Normalize()
				d.testNamespaces[em] = nil
			default:
				panic(fmt.Sprintf("unexpected string prefix on %q", x))
			}
		default:
			panic(fmt.Sprintf("unexpected data type: %T", item))
		}
	}

	if !insertedDoubleDefault {
		em := acl.NewEnterpriseMetaWithPartition("default", "default")
		em.Normalize()
		d.testNamespaces[em] = &pbnamespace.Namespace{
			Partition:   "default",
			Name:        "foo",
			CreateIndex: 1,
			ModifyIndex: 2,
		}
	}
}

func (d *EnterpriseACLResolverTestDelegate) UseDefaultData() {
	d.testNamespaces = nil
}

func (d *EnterpriseACLResolverTestDelegate) ResolveEnterpriseNamespace(entMeta *acl.EnterpriseMeta) (bool, *pbnamespace.Namespace, error) {
	if !d.localNamespaces {
		return false, nil, nil
	}

	if d.testNamespaces != nil {
		entMeta.Normalize()
		if ns, ok := d.testNamespaces[*entMeta]; ok {
			if ns != nil {
				return true, ns, nil
			}
		}
	}

	// Pretend like they're ALL deleted.
	//
	// it's the delegate's responsibility to translate the deleted namespaces
	// into a not found error
	return true, nil, acl.ErrNotFound
}

func (_ *EnterpriseACLResolverTestDelegate) DatacenterSupportsNamespaces() bool {
	return true
}

func (d *EnterpriseACLResolverTestDelegate) RPC(method string, args interface{}, reply interface{}) (bool, error) {
	switch method {
	case "Namespace.Read":
		if d.namespaceResolveFn != nil {
			return true, d.namespaceResolveFn(args.(*pbnamespace.NamespaceReadRequest), reply.(*pbnamespace.NamespaceResponse))
		}
		// unlike the OSS ones we have to have some default implementation here so that the general/oss tests can run
		// with an enterprise build
		resp := reply.(*pbnamespace.NamespaceResponse)
		req := args.(*pbnamespace.NamespaceReadRequest)
		if req.Name == pbnamespace.DefaultName {
			resp.Namespace = &pbnamespace.Namespace{
				Partition: pbpartition.DefaultName,
				Name:      pbnamespace.DefaultName,
			}
		} else {
			resp.Namespace = nil
		}
		if resp.QueryMeta == nil {
			resp.QueryMeta = &pbcommon.QueryMeta{}
		}
		resp.QueryMeta.Index = 1
		return true, nil
	}
	return false, nil
}

func (d *EnterpriseACLResolverTestDelegate) Reset() {
	d.namespaceCached = false
}

func (d *EnterpriseACLResolverTestDelegate) defaultNamespaceReadFn(errAfterCached error) func(args *pbnamespace.NamespaceReadRequest, reply *pbnamespace.NamespaceResponse) error {
	return func(args *pbnamespace.NamespaceReadRequest, reply *pbnamespace.NamespaceResponse) error {
		if !d.namespaceCached {
			err := d.plainNamespaceReadFn(args, reply)
			d.namespaceCached = true
			return err
		}
		return errAfterCached
	}
}

func (d *EnterpriseACLResolverTestDelegate) plainNamespaceReadFn(args *pbnamespace.NamespaceReadRequest, reply *pbnamespace.NamespaceResponse) error {
	if d.testNamespaces != nil {
		entMeta := acl.NewEnterpriseMetaWithPartition(args.Partition, args.Name)
		entMeta.Normalize()
		if ns := d.testNamespaces[entMeta]; ns != nil {
			reply.Namespace = ns
			return nil
		}
	}
	// Pretend like they're ALL deleted.
	// it's the delegate's responsibility to translate the deleted namespaces
	// into a not found error
	return acl.ErrNotFound
}

func TestACLResolver_Enterprise_LocalNamespaces(t *testing.T) {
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
			localNamespaces: true,
		},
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

// TODO(rb): switch all of acl_test.go to use delegate.UseTestLocalData(nil)
// and delete the weird global functions.

func testACLResolver_enterprise_variousTokens(t *testing.T, delegate *ACLResolverTestDelegate) {
	t.Helper()

	// Make this test easier to understand by isolating the data used for the
	// test in this function.
	delegate.UseTestLocalData(nil)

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
	}

	runTwiceAndReset := func(name string, f func(t *testing.T)) {
		t.Helper()
		defer reset() // reset the stateful resolve AND blow away the cache

		t.Run(name+" (no-cache)", f)
		delegate.Reset() // allow the stateful resolve functions to reset
		t.Run(name+" (cached)", f)
	}

	runTwiceAndReset("Deleted Namespace", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "9beeb445-b6d2-4da5-9f80-05f33908fd2e",
				SecretID:   "bar-token",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{ServiceName: "bar"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
		})
		_, err := r.ResolveToken("bar-token")
		require.Error(t, err)
		require.True(t, acl.IsErrNotFound(err))
	})

	runTwiceAndReset("Deleted Partition", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "9beeb445-b6d2-4da5-9f80-05f33908fd2e",
				SecretID:   "bar-token",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{ServiceName: "bar"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "bar", Namespace: "default"},
			},
		})
		_, err := r.ResolveToken("bar-token")
		require.Error(t, err)
		require.True(t, acl.IsErrNotFound(err))
	})

	runTwiceAndReset("No Default ACLs", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "a3b5ae84-708f-4502-b7d5-49914b73ea70",
				SecretID:   "foo-token",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: "foo-policy"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			&structs.ACLPolicy{
				ID:             "foo-policy",
				Name:           "foo-policy",
				Description:    "foo-policy",
				Rules:          `key_prefix "foo" { policy = "write" }`,
				Syntax:         acl.SyntaxCurrent,
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			&pbnamespace.Namespace{
				Partition:   "default",
				Name:        "foo",
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.KeyWrite("foo/bar", authContext("", "bar")))
	})

	runTwiceAndReset("No Default ACLs in Partition", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "a3b5ae84-708f-4502-b7d5-49914b73ea70",
				SecretID:   "foo-token",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: "foo-policy"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "bar"},
			},
			&structs.ACLPolicy{
				ID:             "foo-policy",
				Name:           "foo-policy",
				Description:    "foo-policy",
				Rules:          `key_prefix "foo" { policy = "write" }`,
				Syntax:         acl.SyntaxCurrent,
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "bar"},
			},
			&pbnamespace.Namespace{
				Partition:   "blah",
				Name:        "bar",
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", authContext("blah", "bar")))
		require.Equal(t, acl.Deny, authz.KeyWrite("foo/bar", authContext("blah", "other")))
		// default partition isn't touched
		require.Equal(t, acl.Deny, authz.KeyWrite("foo/bar", authContext("", "bar")))
		require.Equal(t, acl.Deny, authz.KeyWrite("foo/bar", authContext("", "other")))
	})

	runTwiceAndReset("Default Policy", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "ed0d35a3-b8cb-4e20-bc96-d6051314a32a",
				SecretID:   "baz-token",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{ServiceName: "baz"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "baz"},
			},
			&structs.ACLPolicy{
				ID:          "ns-discovery-policy",
				Name:        "ns-discovery-policy",
				Description: "ns-discovery-policy",
				Rules:       `namespace_prefix "" {node_prefix "" { policy = "read" } service_prefix "" { policy = "read" }}`,
				Syntax:      acl.SyntaxCurrent,
				RaftIndex:   structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			},
			&pbnamespace.Namespace{
				Partition: "default",
				Name:      "baz",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{
						{ID: "ns-discovery-policy"},
					},
				},
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("baz-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("", "fake")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("", "baz")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.KeyRead("key", authContext("", "foo")))
	})

	runTwiceAndReset("Default Policy in Partition", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "ed0d35a3-b8cb-4e20-bc96-d6051314a32a",
				SecretID:   "baz-token",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{ServiceName: "baz"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "baz"},
			},
			&structs.ACLPolicy{
				ID:             "ns-discovery-policy",
				Name:           "ns-discovery-policy",
				Description:    "ns-discovery-policy",
				Rules:          `namespace_prefix "" {node_prefix "" { policy = "read" } service_prefix "" { policy = "read" }}`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "default"},
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			},
			&pbnamespace.Namespace{
				Partition: "blah",
				Name:      "baz",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{
						{ID: "ns-discovery-policy"},
					},
				},
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("baz-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("blah", "fake")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("blah", "foo")))
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("blah", "baz")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("blah", "foo")))
		require.Equal(t, acl.Deny, authz.KeyRead("key", authContext("blah", "foo")))
		// default partition isn't touched
		require.Equal(t, acl.Deny, authz.NodeRead("node", authContext("", "fake")))
		require.Equal(t, acl.Deny, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.NodeRead("node", authContext("", "baz")))
		require.Equal(t, acl.Deny, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.KeyRead("key", authContext("", "foo")))
	})

	runTwiceAndReset("Default Role", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "8b750e6f-c566-476a-a7c9-6ebcd8b59e6e",
				SecretID:   "bazrole-token",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{ServiceName: "bazrole"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "baz"},
			},
			&structs.ACLRole{
				ID:          "ns-discovery-role",
				Name:        "ns-discovery-role",
				Description: "ns-discovery-role",
				Policies: []structs.ACLRolePolicyLink{
					{ID: "ns-discovery-policy"},
				},
				RaftIndex: structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			},
			&structs.ACLPolicy{
				ID:          "ns-discovery-policy",
				Name:        "ns-discovery-policy",
				Description: "ns-discovery-policy",
				Rules:       `namespace_prefix "" {node_prefix "" { policy = "read" } service_prefix "" { policy = "read" }}`,
				Syntax:      acl.SyntaxCurrent,
				RaftIndex:   structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			},
			&pbnamespace.Namespace{
				Partition: "default",
				Name:      "baz",
				ACLs: &pbnamespace.NamespaceACLConfig{
					RoleDefaults: []*pbacl.ACLLink{
						{ID: "ns-discovery-role"},
					},
				},
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("bazrole-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("", "fake")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("", "bazrole")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.KeyRead("key", authContext("", "bazrole")))
	})

	runTwiceAndReset("Default Role in Partition", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "8b750e6f-c566-476a-a7c9-6ebcd8b59e6e",
				SecretID:   "bazrole-token",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{ServiceName: "bazrole"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "baz"},
			},
			&structs.ACLRole{
				ID:          "ns-discovery-role",
				Name:        "ns-discovery-role",
				Description: "ns-discovery-role",
				Policies: []structs.ACLRolePolicyLink{
					{ID: "ns-discovery-policy"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "default"},
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			},
			&structs.ACLPolicy{
				ID:             "ns-discovery-policy",
				Name:           "ns-discovery-policy",
				Description:    "ns-discovery-policy",
				Rules:          `namespace_prefix "" {node_prefix "" { policy = "read" } service_prefix "" { policy = "read" }}`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "default"},
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			},
			&pbnamespace.Namespace{
				Partition: "blah",
				Name:      "baz",
				ACLs: &pbnamespace.NamespaceACLConfig{
					RoleDefaults: []*pbacl.ACLLink{
						{ID: "ns-discovery-role"},
					},
				},
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("bazrole-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("blah", "fake")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("blah", "foo")))
		require.Equal(t, acl.Allow, authz.NodeRead("node", authContext("blah", "bazrole")))
		require.Equal(t, acl.Allow, authz.ServiceRead("service", authContext("blah", "foo")))
		require.Equal(t, acl.Deny, authz.KeyRead("key", authContext("blah", "bazrole")))
		// default partition isn't touched
		require.Equal(t, acl.Deny, authz.NodeRead("node", authContext("", "fake")))
		require.Equal(t, acl.Deny, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.NodeRead("node", authContext("", "bazrole")))
		require.Equal(t, acl.Deny, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.KeyRead("key", authContext("", "bazrole")))
	})

	runTwiceAndReset("Anonymous", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "00000000-0000-0000-0000-000000000002",
				SecretID:   anonymousToken,
				Policies: []structs.ACLTokenPolicyLink{
					{ID: "node-wr"},
				},
			},
			&structs.ACLPolicy{
				ID:          "node-wr",
				Name:        "node-wr",
				Description: "node-wr",
				Rules:       `node_prefix "" { policy = "write"}`,
				Syntax:      acl.SyntaxCurrent,
				Datacenters: []string{"dc1"},
				RaftIndex:   structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
			},
		})
		authz, err := r.ResolveToken("")
		require.NoError(t, err)
		// the policy assigned to the anon token should have operator read
		require.Equal(t, acl.Allow, authz.NodeWrite("foo", authContext("", "default")), "Identity: %+v", authz.ACLIdentity)

		// the defaults applied in the default namespace should not be used for the anonymous token
		require.Equal(t, acl.Deny, authz.NodeRead("node", authContext("", "fake")))
		require.Equal(t, acl.Deny, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.NodeRead("node", authContext("", "bazrole")))
		require.Equal(t, acl.Deny, authz.ServiceRead("service", authContext("", "foo")))
		require.Equal(t, acl.Deny, authz.KeyRead("key", authContext("", "bazrole")))
	})

	runTwiceAndReset("Namespace Manager", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "cbbb89de-9d25-48e2-b565-fcefd46ee438",
				SecretID:   "nsmanager",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: "namespace-management"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			&structs.ACLPolicy{
				ID:             "namespace-management",
				Name:           "namespace-management",
				Rules:          structs.ACLPolicyNamespaceManagement,
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			&pbnamespace.Namespace{
				Partition:   "default",
				Name:        "foo",
				CreateIndex: 1,
				ModifyIndex: 2,
			},
			&pbnamespace.Namespace{
				Partition:   "default",
				Name:        "default",
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("nsmanager")
		require.NoError(t, err)
		require.Equal(t, acl.Allow, authz.IntentionWrite("web", authContext("", "foo")))
	})

	runTwiceAndReset("Namespace Manager in Partition", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "cbbb89de-9d25-48e2-b565-fcefd46ee438",
				SecretID:   "nsmanager",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: "namespace-management"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "foo"},
			},
			&structs.ACLPolicy{
				ID:             "namespace-management",
				Name:           "namespace-management",
				Rules:          structs.ACLPolicyNamespaceManagement,
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah", Namespace: "foo"},
			},
			&pbnamespace.Namespace{
				Partition:   "blah",
				Name:        "foo",
				CreateIndex: 1,
				ModifyIndex: 2,
			},
			&pbnamespace.Namespace{
				Partition:   "blah",
				Name:        "default",
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
		authz, err := r.ResolveToken("nsmanager")
		require.NoError(t, err)
		require.Equal(t, acl.Allow, authz.IntentionWrite("web", authContext("blah", "foo")))
		// default partition isn't touched
		require.Equal(t, acl.Deny, authz.IntentionWrite("web", authContext("", "foo")))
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

	insertTestData := func(delegate *ACLResolverTestDelegate) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "a3b5ae84-708f-4502-b7d5-49914b73ea70",
				SecretID:   "foo-token",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: "foo-policy"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			&structs.ACLPolicy{
				ID:             "foo-policy",
				Name:           "foo-policy",
				Description:    "foo-policy",
				Rules:          `key_prefix "foo" { policy = "write" }`,
				Syntax:         acl.SyntaxCurrent,
				RaftIndex:      structs.RaftIndex{CreateIndex: 1, ModifyIndex: 2},
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			&pbnamespace.Namespace{
				Partition:   "default",
				Name:        "foo",
				CreateIndex: 1,
				ModifyIndex: 2,
			},
		})
	}

	t.Run("Deny", func(t *testing.T) {
		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
			EnterpriseACLResolverTestDelegate: EnterpriseACLResolverTestDelegate{
				localNamespaces: false,
				namespaceResolveFn: func(*pbnamespace.NamespaceReadRequest, *pbnamespace.NamespaceResponse) error {
					return errRPC
				},
			},
		}
		insertTestData(delegate)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "deny"
			config.ACLConfig = &acl.Config{EnterpriseConfig: acl.EnterpriseConfig{DefaultNamespaceName: "default"}}
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, authz.Authorizer, acl.DenyAll())

		requireIdentityCached(t, r, "namespace:default/foo", false, "not present")
	})

	t.Run("Allow", func(t *testing.T) {
		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
			EnterpriseACLResolverTestDelegate: EnterpriseACLResolverTestDelegate{
				localNamespaces: false,
				namespaceResolveFn: func(*pbnamespace.NamespaceReadRequest, *pbnamespace.NamespaceResponse) error {
					return errRPC
				},
			},
		}
		insertTestData(delegate)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "allow"
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, authz.Authorizer, acl.AllowAll())

		requireIdentityCached(t, r, "namespace:default/foo", false, "not present")
	})

	t.Run("Expired-Namespace", func(t *testing.T) {
		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(errRPC)

		insertTestData(delegate)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "deny"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", authContext("", "foo")))

		requireIdentityCached(t, r, "namespace:default/foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz2)
		require.NotEqual(t, authz, authz2)
		require.Equal(t, acl.Deny, authz2.KeyWrite("foo/bar", authContext("", "foo")))

		requireIdentityCached(t, r, "namespace:default/foo", false, "not present")
	})

	t.Run("Expired-Namespace", func(t *testing.T) {
		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(errRPC)

		insertTestData(delegate)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "deny"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", authContext("", "foo")))

		requireIdentityCached(t, r, "namespace:default/foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz2)
		require.NotEqual(t, authz, authz2)
		require.Equal(t, acl.Deny, authz2.KeyWrite("foo/bar", authContext("", "foo")))

		requireIdentityCached(t, r, "namespace:default/foo", false, "not present")
	})

	t.Run("Extend-Cache-Namespace", func(t *testing.T) {
		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(errRPC)

		insertTestData(delegate)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "extend-cache"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", authContext("", "foo")))

		requireIdentityCached(t, r, "namespace:default/foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		verifyAuthorizerChain(t, authz, authz2)
		require.Equal(t, acl.Allow, authz2.KeyWrite("foo/bar", authContext("", "foo")))

		requireIdentityCached(t, r, "namespace:default/foo", true, "not present")
	})

	t.Run("Async-Cache-Namespace", func(t *testing.T) {
		delegate := &ACLResolverTestDelegate{
			enabled:       true,
			datacenter:    "dc1",
			legacy:        false,
			localTokens:   true,
			localPolicies: true,
			localRoles:    true,
		}

		delegate.EnterpriseACLResolverTestDelegate.namespaceResolveFn = delegate.defaultNamespaceReadFn(nil)

		insertTestData(delegate)

		r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
			config.Config.ACLDownPolicy = "async-cache"
			config.Config.ACLTokenTTL = 0
		})

		authz, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		require.Equal(t, acl.Allow, authz.KeyWrite("foo/bar", authContext("", "foo")))

		requireIdentityCached(t, r, "namespace:default/foo", true, "not present")

		authz2, err := r.ResolveToken("foo-token")
		require.NoError(t, err)
		require.NotNil(t, authz)
		verifyAuthorizerChain(t, authz, authz2)
		require.Equal(t, acl.Allow, authz2.KeyWrite("foo/bar", authContext("", "foo")))

		retry.Run(t, func(t *retry.R) {
			_, err := r.ResolveToken("foo-token")
			require.Error(t, err)
			require.Equal(t, NamespaceNotFoundError{Name: "foo", Partition: "default"}, err)
		})

		requireIdentityCached(t, r, "namespace:default/foo", false, "not present")
	})
}

func newTestACLFilter(t *testing.T, authz acl.Authorizer) *aclFilter {
	return newACLFilter(authz, testutil.Logger(t))
}

func buildAuthz(t *testing.T, rules, nsName string, aclConfig *acl.Config) acl.Authorizer {
	policy, err := acl.NewPolicyFromSource(rules, acl.SyntaxCurrent, aclConfig, &acl.EnterprisePolicyMeta{Namespace: nsName})
	require.NoError(t, err)

	authz, err := acl.NewPolicyAuthorizerWithDefaults(acl.DenyAll(), []*acl.Policy{policy}, aclConfig)
	require.NoError(t, err)

	return authz
}

func buildAuthzResolver(t *testing.T, rules, nsName string, aclConfig *acl.Config) resolver.Result {
	authz := buildAuthz(t, rules, nsName, aclConfig)
	return resolver.Result{Authorizer: authz}
}

func buildACLFilter(t *testing.T, rules, nsName string, aclConfig *acl.Config) *aclFilter {
	return newTestACLFilter(t, buildAuthz(t, rules, nsName, aclConfig))
}

var aclRulesTpl = template.Must(template.New("ACL Rules").Parse(`
{{range .}}
	{{if ne .Name ""}}
		namespace "{{ .Name }}" {
	{{end}}

	{{range .Rules}}
		{{if ne .Segment "" }}
			{{ .Resource }} "{{ .Segment }}" {
				policy = "{{ .Policy }}"
			}
		{{else}}
			{{ .Resource }} = "{{ .Policy }}"
		{{end}}
	{{end}}

	{{if ne .Name ""}}
		}
	{{end}}
{{end}}
`))

type ruleInfo struct {
	Resource string
	Segment  string
	Policy   string
}

type nsRules struct {
	Name  string
	Rules []ruleInfo
}

func serviceReadPolicyWithParams(t *testing.T, nsName, node, service string) string {
	var buf bytes.Buffer

	var rules []ruleInfo

	if node != "" {
		rules = append(rules, ruleInfo{Resource: "node", Segment: node, Policy: "read"})
	}
	if service != "" {
		rules = append(rules, ruleInfo{Resource: "service", Segment: service, Policy: "read"})
	}

	err := aclRulesTpl.Execute(&buf, []nsRules{{Name: nsName, Rules: rules}})
	require.NoError(t, err)

	return buf.String()
}

func TestACL_Enterprise_filterHealthChecks(t *testing.T) {
	t.Parallel()
	// Create some health checks.
	fill := func() structs.HealthChecks {
		return structs.HealthChecks{
			&structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check1",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		hc := fill()
		filt := newTestACLFilter(t, acl.AllowAll())
		filt.filterHealthChecks(&hc)
		require.Len(t, hc, 1, "missing health check")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		hc := fill()
		filt := newTestACLFilter(t, acl.DenyAll())
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "shouldn't have any health check")
	})

	// has service but not node privileges should be filtered
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "should have filtered the check")
	})

	// has node but not service privileges should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "should have filtered the check")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Empty(t, hc, "should have filtered the check")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		hc := fill()
		filt.filterHealthChecks(&hc)
		require.Len(t, hc, 1, "should not have filtered the check")
	})
}

func TestACL_Enterprise_filterServices(t *testing.T) {
	t.Parallel()
	// Create some services
	fill := func() structs.Services {
		return structs.Services{
			"service1": []string{},
			"service2": []string{},
			"consul":   []string{},
		}
	}

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		filt := newTestACLFilter(t, acl.AllowAll())
		services := fill()
		filt.filterServices(services, &fooMeta)
		require.Len(t, services, 3)
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		filt := newTestACLFilter(t, acl.DenyAll())
		services := fill()
		filt.filterServices(services, &fooMeta)
		require.Empty(t, services)
	})

	// Try restrictive filtering with version 8 enforcement.
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, `service_prefix "service" { policy = "read" }`, "bar", aclConfig)
		services := fill()
		filt.filterServices(services, &fooMeta)
		require.Empty(t, services)
	})

	t.Run("good", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, `service_prefix "service" { policy = "read" }`, "foo", aclConfig)
		services := fill()
		filt.filterServices(services, &fooMeta)
		require.Len(t, services, 2, "should have filtered only `consul")
	})

	t.Run("exported cross-partition", func(t *testing.T) {
		logger := testutil.Logger(t)
		store := state.NewStateStore(nil)
		aclConfig := newACLConfig(&partitionInfo{stateFunc: func() *state.Store {
			return store
		}}, logger)
		defer aclConfig.Close()
		aclConfig.LocalPartition = "foo"

		require.NoError(t, store.PartitionWrite(1, &pbpartition.Partition{Name: "bar"}))
		conf := structs.ExportedServicesConfigEntry{
			Name: "bar",
			Services: []structs.ExportedService{
				{
					Name: "service1",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "foo",
						},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("bar"),
		}
		require.NoError(t, conf.Normalize())
		require.NoError(t, store.EnsureConfigEntry(1, &conf))

		filt := buildACLFilter(t, `partition "foo" {
			service "anything" { policy = "write" }
		}`, "default", aclConfig)
		services := fill()
		filt.filterServices(services, structs.DefaultEnterpriseMetaInPartition("bar"))
		require.Len(t, services, 1, "should have kept only 'service1'")
		require.Contains(t, services, "service1")
	})
}

func TestACL_Enterprise_filterServiceNodes(t *testing.T) {
	t.Parallel()
	// Create some service nodes.
	fill := func() structs.ServiceNodes {
		return structs.ServiceNodes{
			&structs.ServiceNode{
				Node:           "node1",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		serviceNodes := fill()
		filt := newTestACLFilter(t, acl.AllowAll())
		filt.filterServiceNodes(&serviceNodes)
		require.Len(t, serviceNodes, 1, "missing service node")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		serviceNodes := fill()
		filt := newTestACLFilter(t, acl.DenyAll())
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "shouldn't have any health service node")
	})

	// has service but not node privileges should be filtered
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "should have filtered the service node")
	})

	// has node but not service privileges should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "should have filtered the service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Empty(t, serviceNodes, "should have filtered the service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		serviceNodes := fill()
		filt.filterServiceNodes(&serviceNodes)
		require.Len(t, serviceNodes, 1, "should not have filtered the service node")
	})
}

func TestACL_Enterprise_filterNodeServices(t *testing.T) {
	t.Parallel()
	// Create some node services.
	fill := func() *structs.NodeServices {
		return &structs.NodeServices{
			Node: &structs.Node{
				Node: "node1",
			},
			Services: map[string]*structs.NodeService{
				"web": {
					ID:             "web",
					Service:        "web",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		nodeServices := fill()
		filt := newTestACLFilter(t, acl.AllowAll())
		filt.filterNodeServices(&nodeServices)
		require.NotNil(t, nodeServices)
		require.Len(t, nodeServices.Services, 1, "missing node service")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		nodeServices := fill()
		filt := newTestACLFilter(t, acl.DenyAll())
		filt.filterNodeServices(&nodeServices)
		require.Nil(t, nodeServices)
	})

	// has service but not node privileges - whole thing should be nullified
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		require.Nil(t, nodeServices)
	})

	// has node but not service privileges, only the service should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		require.NotNil(t, nodeServices)
		require.Empty(t, nodeServices.Services, "should have filtered the node service")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		// because of node:read in the bar namespace the node will still be returned
		require.NotNil(t, nodeServices)
		// but all the services will be filtered
		require.Empty(t, nodeServices.Services, "should have filtered the node service")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		nodeServices := fill()
		filt.filterNodeServices(&nodeServices)
		require.NotNil(t, nodeServices)
		require.Len(t, nodeServices.Services, 1, "should not have filtered the node service")
	})
}

func TestACL_Enterprise_filterCheckServiceNodes(t *testing.T) {
	t.Parallel()
	// Create some nodes.
	fill := func() structs.CheckServiceNodes {
		return structs.CheckServiceNodes{
			structs.CheckServiceNode{
				Node: &structs.Node{
					Node: "node1",
				},
				Service: &structs.NodeService{
					ID:             "web",
					Service:        "web",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
				Checks: structs.HealthChecks{
					&structs.HealthCheck{
						Node:           "node1",
						CheckID:        "check1",
						ServiceName:    "web",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		checkServiceNodes := fill()
		filt := newTestACLFilter(t, acl.AllowAll())
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Len(t, checkServiceNodes, 1, "missing check service node")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		checkServiceNodes := fill()
		filt := newTestACLFilter(t, acl.DenyAll())
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes)
	})

	// has service but not node privileges - whole thing should be nullified
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes, "should have filtered it")
	})

	// has node but not service privileges, only the service should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes, "should have filtered the check service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Empty(t, checkServiceNodes, "should have filtered the check service node")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		checkServiceNodes := fill()
		filt.filterCheckServiceNodes(&checkServiceNodes)
		require.Len(t, checkServiceNodes, 1, "should not have filtered the check service node")
	})
}

func TestACL_Enterprise_filterCoordinates(t *testing.T) {
	t.Parallel()

	// Create some coordinates.
	newCoords := func() structs.Coordinates {
		return structs.Coordinates{
			&structs.Coordinate{
				Node:  "node1",
				Coord: generateRandomCoordinate(),
			},
			&structs.Coordinate{
				Node:  "node2",
				Coord: generateRandomCoordinate(),
			},
			&structs.Coordinate{
				Node:      "node1",
				Coord:     generateRandomCoordinate(),
				Partition: "foo",
			},
			&structs.Coordinate{
				Node:      "node3",
				Coord:     generateRandomCoordinate(),
				Partition: "foo",
			},
			&structs.Coordinate{
				Node:      "node2",
				Coord:     generateRandomCoordinate(),
				Partition: "bar",
			},
			&structs.Coordinate{
				Node:      "node4",
				Coord:     generateRandomCoordinate(),
				Partition: "bar",
			},
		}
	}

	stringify := func(coords structs.Coordinates) []string {
		var out []string
		for _, c := range coords {
			out = append(out, fmt.Sprintf("%s/%s/%s", c.PartitionOrDefault(), c.Node, c.Segment))
		}
		sort.Strings(out)
		return out
	}

	type testcase struct {
		authz          acl.Authorizer
		policy         string
		tokenPartition string
		expect         []string
	}

	cases := map[string]testcase{
		"allow all": {
			authz: acl.AllowAll(),
			expect: []string{
				"bar/node2/",
				"bar/node4/",
				"default/node1/",
				"default/node2/",
				"foo/node1/",
				"foo/node3/",
			},
		},
		"deny all": {
			authz:  acl.DenyAll(),
			expect: nil,
		},
		"only foo with default deny": {
			authz:  acl.DenyAll(),
			policy: ` partition "foo" { node_prefix "" { policy = "read" } } `,
			expect: []string{
				"foo/node1/",
				"foo/node3/",
			},
		},
		"only default with default deny": {
			authz:  acl.DenyAll(),
			policy: ` partition "default" { node_prefix "" { policy = "read" } } `,
			expect: []string{
				"default/node1/",
				"default/node2/",
			},
		},
		"only foo with default deny via partitioned token": {
			authz:          acl.DenyAll(),
			policy:         ` node_prefix "" { policy = "read" } `,
			tokenPartition: "foo",
			expect: []string{
				"foo/node1/",
				"foo/node3/",
			},
		},
		"only default with default deny via partitioned token": {
			authz:          acl.DenyAll(),
			policy:         ` node_prefix "" { policy = "read" } `,
			tokenPartition: "default",
			expect: []string{
				"default/node1/",
				"default/node2/",
			},
		},
		"only one node in a partition": {
			authz:  acl.DenyAll(),
			policy: ` partition "foo" { node "node3" { policy = "read" } } `,
			expect: []string{
				"foo/node3/",
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if tc.policy != "" {
				aclConfig := &acl.Config{
					WildcardName: "*",
					EnterpriseConfig: acl.EnterpriseConfig{
						DefaultNamespaceName:  "default",
						WildcardNamespaceName: "*",
						DefaultPartitionName:  "default",
					},
				}
				entPolicyMeta := &acl.EnterprisePolicyMeta{
					Partition: tc.tokenPartition,
				}

				policy, err := acl.NewPolicyFromSource(tc.policy, acl.SyntaxCurrent, aclConfig, entPolicyMeta)
				require.NoError(t, err)
				perms, err := acl.NewPolicyAuthorizerWithDefaults(tc.authz, []*acl.Policy{policy}, aclConfig)
				require.NoError(t, err)
				tc.authz = perms
			}
			filt := newTestACLFilter(t, tc.authz)

			coords := newCoords()
			filt.filterCoordinates(&coords)

			require.Equal(t, tc.expect, stringify(coords))
		})
	}
}

func TestACL_Enterprise_filterNodeDump(t *testing.T) {
	t.Parallel()
	// Create a node dump.
	fill := func() structs.NodeDump {
		return structs.NodeDump{
			&structs.NodeInfo{
				Node: "node1",
				Services: []*structs.NodeService{
					{
						ID:             "web",
						Service:        "web",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				},
				Checks: []*structs.HealthCheck{
					{
						Node:           "node1",
						CheckID:        "check1",
						ServiceName:    "web",
						EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
					},
				},
			},
		}
	}

	rules := func(t *testing.T, node, service bool) string {
		nodeStr := ""
		serviceStr := ""

		if node {
			nodeStr = "node1"
		}
		if service {
			serviceStr = "web"
		}
		return serviceReadPolicyWithParams(t, "", nodeStr, serviceStr)
	}

	// Try permissive filtering.
	t.Run("AllowAll", func(t *testing.T) {
		nd := fill()
		filt := newTestACLFilter(t, acl.AllowAll())
		filt.filterNodeDump(&nd)
		require.Len(t, nd, 1, "missing check service node")
	})

	// Try restrictive filtering.
	t.Run("DenyAll", func(t *testing.T) {
		nd := fill()
		filt := newTestACLFilter(t, acl.DenyAll())
		filt.filterNodeDump(&nd)
		require.Empty(t, nd)
	})

	// has service but not node privileges - whole thing should be nullified
	t.Run("no-node-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, false, true), "foo", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		require.Empty(t, nd, "should have filtered it")
	})

	// has node but not service privileges, only the service should be filtered
	t.Run("no-service-privs", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, false), "foo", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		require.Len(t, nd, 1, "should not have filtered the node")
		require.Empty(t, nd[0].Services, "should have filtered the services")
		require.Empty(t, nd[0].Checks, "should have filtered the checks")
	})

	// has service & node privs but in the wrong namespace
	t.Run("wrong-ns", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "bar", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		// can still se the node because having node:read in any ns allows it
		require.Len(t, nd, 1, "should not have filtered the node")
		require.Empty(t, nd[0].Services, "should have filtered the services")
		require.Empty(t, nd[0].Checks, "should have filtered the checks")
	})

	// has service & node privs but in the wrong namespace
	t.Run("not-filtered", func(t *testing.T) {
		logger := testutil.Logger(t)
		aclConfig := newACLConfig(nil, logger)
		defer aclConfig.Close()

		filt := buildACLFilter(t, rules(t, true, true), "foo", aclConfig)
		nd := fill()
		filt.filterNodeDump(&nd)
		require.Len(t, nd, 1, "should not have filtered the node")
		require.Len(t, nd[0].Services, 1, "should not have filtere the services")
		require.Len(t, nd[0].Checks, 1, "should not have filtere the checks")
	})
}

func TestACL_Enterprise_vetRegisterWithACL(t *testing.T) {
	t.Parallel()

	testGoodNS := "foo"
	testBadNS := "bar"
	testNodeName := "tnode"
	testServiceID := "3be7e7ea-88ab-4865-a9fa-d77190ff9c25"
	testServiceName := "svc1"
	testCheckServiceID := "3eb8d4e2-4a5b-4048-8155-6c9a6db3cba9"
	testCheckServiceName := "svc2"
	testOtherServiceName := "svc3"

	rules := func(t *testing.T, rules []nsRules) string {
		var buf bytes.Buffer
		err := aclRulesTpl.Execute(&buf, rules)
		require.NoError(t, err)
		return buf.String()
	}

	fill := func(modify bool, nodeCheck bool) (*structs.RegisterRequest, *structs.NodeServices) {
		address := "198.18.9.11"
		modifiedAddress := address

		if modify {
			modifiedAddress = "198.18.9.12"
		}
		reg := structs.RegisterRequest{
			ID:      "30664b69-b671-45a4-9d1c-c1c46ac36e6e",
			Node:    testNodeName,
			Address: modifiedAddress,
			Service: &structs.NodeService{
				ID:             testServiceID,
				Service:        testServiceName,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: testGoodNS},
			},
			Checks: []*structs.HealthCheck{
				{
					Node:           testNodeName,
					CheckID:        "some-check",
					Name:           "some-check",
					ServiceID:      testCheckServiceID,
					ServiceName:    testCheckServiceName,
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: testGoodNS},
				},
			},
		}

		if nodeCheck {
			reg.Checks = append(reg.Checks, &structs.HealthCheck{
				Node:           testNodeName,
				CheckID:        "some-node-check",
				Name:           "some-node-check",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			})
		}

		ns := structs.NodeServices{
			Node: &structs.Node{
				ID:      "30664b69-b671-45a4-9d1c-c1c46ac36e6e",
				Node:    testNodeName,
				Address: address,
			},
			Services: map[string]*structs.NodeService{
				testServiceID: {
					ID:             testServiceID,
					Service:        testOtherServiceName,
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: testGoodNS},
				},
				testCheckServiceID: {
					ID:             testCheckServiceID,
					Service:        testCheckServiceName,
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: testGoodNS},
				},
			},
		}

		return &reg, &ns
	}

	type testCase struct {
		rules     []nsRules
		modify    bool
		nodeCheck bool
		err       error
	}

	nodeRead := ruleInfo{Resource: "node", Segment: testNodeName, Policy: "read"}
	nodeWrite := ruleInfo{Resource: "node", Segment: testNodeName, Policy: "write"}
	serviceWrite := ruleInfo{Resource: "service", Segment: testServiceName, Policy: "write"}
	otherServiceWrite := ruleInfo{Resource: "service", Segment: testOtherServiceName, Policy: "write"}
	checkServiceWrite := ruleInfo{Resource: "service", Segment: testCheckServiceName, Policy: "write"}

	cases := map[string]testCase{
		"no-node-write": {
			rules: []nsRules{
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						// not granting node:write
						nodeRead,
						serviceWrite,
						otherServiceWrite,
						checkServiceWrite,
					},
				},
			},
			modify:    true,
			nodeCheck: true,
			err:       acl.PermissionDeniedError{Resource: acl.ResourceNode, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "tnode", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"node-write-not-needed": {
			rules: []nsRules{
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						// not granting node:write
						nodeRead,
						serviceWrite,
						otherServiceWrite,
						checkServiceWrite,
					},
				},
			},
			modify:    false,
			nodeCheck: false,
			err:       nil,
		},
		"no-service-write": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						nodeRead,
						// not granting service:write at all
						//serviceWrite,
						otherServiceWrite,
						checkServiceWrite,
					},
				},
			},
			modify: true,
			err:    acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc1", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"no-service-write-wrong-ns": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						nodeRead,
						otherServiceWrite,
						checkServiceWrite,
					},
				},
				{
					Name: testBadNS,
					Rules: []ruleInfo{
						nodeRead,
						serviceWrite,
					},
				},
			},
			modify: true,
			err:    acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc1", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"no-service-write-other": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						nodeRead,
						serviceWrite,
						// not granting service:write on existing service
						// otherServiceWrite,
						checkServiceWrite,
					},
				},
			},
			modify: true,
			err:    acl.PermissionDeniedError{},
		},
		"no-service-write-other-wrong-ns": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						nodeRead,
						serviceWrite,
						checkServiceWrite,
					},
				},
				{
					Name: testBadNS,
					Rules: []ruleInfo{
						nodeRead,
						otherServiceWrite,
					},
				},
			},
			modify: true,
			err:    acl.PermissionDeniedError{},
		},
		"no-service-write-other-check": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						nodeRead,
						serviceWrite,
						otherServiceWrite,
						// not granting service:write on existing check service
						// checkServiceWrite,
					},
				},
			},
			modify: true,
			err:    acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc2", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"no-service-write-check-wrong-ns": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						nodeRead,
						serviceWrite,
						otherServiceWrite,
						// not granting service:write on existing check service
						// checkServiceWrite,
					},
				},
				{
					Name: testBadNS,
					Rules: []ruleInfo{
						nodeRead,
						checkServiceWrite,
					},
				},
			},
			modify: true,
			err:    acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc2", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"success": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
				{
					Name: testGoodNS,
					Rules: []ruleInfo{
						nodeRead,
						serviceWrite,
						otherServiceWrite,
						checkServiceWrite,
					},
				},
			},
			modify:    true,
			nodeCheck: true,
			err:       nil,
		},
	}

	for name, tcase := range cases {
		name := name
		tcase := tcase

		t.Run(name, func(t *testing.T) {
			logger := testutil.Logger(t)
			aclConfig := newACLConfig(nil, logger)
			defer aclConfig.Close()

			authz := buildAuthzResolver(t, rules(t, tcase.rules), "", aclConfig)

			reg, ns := fill(tcase.modify, tcase.nodeCheck)

			require.Equal(t, tcase.err, vetRegisterWithACL(authz, reg, ns))
		})
	}
}

func TestACL_Enterprise_vetDeregisterWithACL(t *testing.T) {
	t.Parallel()

	testGoodNS := "foo"
	testBadNS := "bar"
	testNodeName := "tnode"
	testServiceID := "3be7e7ea-88ab-4865-a9fa-d77190ff9c25"
	testServiceName := "svc1"
	testCheckServiceID := "3eb8d4e2-4a5b-4048-8155-6c9a6db3cba9"

	rules := func(t *testing.T, rules []nsRules) string {
		var buf bytes.Buffer
		err := aclRulesTpl.Execute(&buf, rules)
		require.NoError(t, err)
		return buf.String()
	}

	type deregType int

	const (
		deregService deregType = iota
		deregServiceCheck
		deregNodeCheck
	)

	fill := func(typ deregType) (*structs.DeregisterRequest, *structs.NodeService, *structs.HealthCheck) {
		reg := structs.DeregisterRequest{
			Node:           testNodeName,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: testGoodNS},
		}

		if typ == deregService {
			reg.ServiceID = testServiceID
		} else {
			reg.CheckID = types.CheckID(testCheckServiceID)
		}

		ns := structs.NodeService{
			ID:             testServiceID,
			Service:        testServiceName,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: testGoodNS},
		}

		hc := structs.HealthCheck{
			Node:    testNodeName,
			CheckID: "some-check",
		}

		if typ == deregServiceCheck {
			hc.ServiceID = testServiceID
			hc.ServiceName = testServiceName
			hc.EnterpriseMeta.Namespace = testGoodNS
		}

		return &reg, &ns, &hc
	}

	type testCase struct {
		rules []nsRules
		typ   deregType
		err   error
	}

	nodeWrite := ruleInfo{Resource: "node", Segment: testNodeName, Policy: "write"}
	serviceRead := ruleInfo{Resource: "service", Segment: testServiceName, Policy: "read"}
	serviceWrite := ruleInfo{Resource: "service", Segment: testServiceName, Policy: "write"}

	cases := map[string]testCase{
		"node-write": {
			rules: []nsRules{
				{
					Name:  pbnamespace.DefaultName,
					Rules: []ruleInfo{nodeWrite},
				},
			},
			typ: deregService,
			err: nil,
		},
		"no-svc-write": {
			rules: []nsRules{
				{
					Name:  testGoodNS,
					Rules: []ruleInfo{serviceRead},
				},
			},
			typ: deregService,
			err: acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc1", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"no-svc-write-check": {
			rules: []nsRules{
				{
					Name:  testGoodNS,
					Rules: []ruleInfo{serviceRead},
				},
			},
			typ: deregServiceCheck,
			err: acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc1", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"svc-write-wrong-ns": {
			rules: []nsRules{
				{
					Name:  testBadNS,
					Rules: []ruleInfo{serviceWrite},
				},
			},
			typ: deregService,
			err: acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc1", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"svc-write-check-wrong-ns": {
			rules: []nsRules{
				{
					Name:  testBadNS,
					Rules: []ruleInfo{serviceWrite},
				},
			},
			typ: deregServiceCheck,
			err: acl.PermissionDeniedError{Resource: acl.ResourceService, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "svc1", Partition: pbpartition.DefaultName, Namespace: testGoodNS}},
		},
		"svc-write": {
			rules: []nsRules{
				{
					Name:  testGoodNS,
					Rules: []ruleInfo{serviceWrite},
				},
			},
			typ: deregService,
			err: nil,
		},
		"svc-write-check": {
			rules: []nsRules{
				{
					Name:  testGoodNS,
					Rules: []ruleInfo{serviceWrite},
				},
			},
			typ: deregServiceCheck,
			err: nil,
		},
		"no-node-write": {
			rules: []nsRules{
				{
					Name:  testGoodNS,
					Rules: []ruleInfo{serviceRead},
				},
			},
			typ: deregNodeCheck,
			err: acl.PermissionDeniedError{Resource: acl.ResourceNode, AccessLevel: acl.AccessWrite, ResourceID: acl.ResourceDescriptor{Name: "tnode", Partition: pbpartition.DefaultName, Namespace: pbnamespace.DefaultName}},
		},
	}

	for name, tcase := range cases {
		name := name
		tcase := tcase

		t.Run(name, func(t *testing.T) {
			logger := testutil.Logger(t)
			aclConfig := newACLConfig(nil, logger)
			defer aclConfig.Close()

			authz := buildAuthzResolver(t, rules(t, tcase.rules), "", aclConfig)

			req, ns, hc := fill(tcase.typ)
			require.Equal(t, tcase.err, vetDeregisterWithACL(authz, req, ns, hc))
		})
	}
}

func TestACL_Enterprise_vetCheckTxnOp(t *testing.T) {
	logger := testutil.Logger(t)
	aclConfig := newACLConfig(nil, logger)
	defer aclConfig.Close()

	svcAuthz := resolver.Result{Authorizer: buildAuthz(t, `service "web" { policy = "write" } node_prefix "" { policy = "read" }`, "foo", aclConfig)}
	nodeAuthz := resolver.Result{Authorizer: buildAuthz(t, `node_prefix "" { policy = "write" }`, "", aclConfig)}

	t.Run("allowed", func(t *testing.T) {
		svcCheckOp := &structs.TxnCheckOp{
			Verb: api.CheckGet,
			Check: structs.HealthCheck{
				ServiceName:    "web",
				ServiceID:      "web",
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo"),
			},
		}
		nodeCheckOp := &structs.TxnCheckOp{
			Verb: api.CheckGet,
			Check: structs.HealthCheck{
				Node:           "test",
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("default"),
			},
		}
		err := vetCheckTxnOp(svcCheckOp, svcAuthz)
		require.NoError(t, err)
		err = vetCheckTxnOp(nodeCheckOp, nodeAuthz)
		require.NoError(t, err)
	})

	t.Run("denied", func(t *testing.T) {
		svcCheckOp := &structs.TxnCheckOp{
			Verb: api.CheckGet,
			Check: structs.HealthCheck{
				ServiceName:    "web",
				ServiceID:      "web",
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("bar"),
			},
		}
		nodeCheckOp := &structs.TxnCheckOp{
			Verb: api.CheckGet,
			Check: structs.HealthCheck{
				Node:           "test",
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo"),
			},
		}
		err := vetCheckTxnOp(svcCheckOp, svcAuthz)
		require.Error(t, err)
		require.Contains(t, err.Error(), acl.ErrPermissionDenied.Error())
		// node:write ignores the namespace and checks if its granted in the default so
		// we need to use the other authz to get it to fail
		err = vetCheckTxnOp(nodeCheckOp, svcAuthz)
		require.Error(t, err)
		require.Contains(t, err.Error(), acl.ErrPermissionDenied.Error())
	})
}

func TestACL_Enterprise_servicePreApply(t *testing.T) {
	logger := testutil.Logger(t)
	aclConfig := newACLConfig(nil, logger)
	defer aclConfig.Close()

	authz := buildAuthzResolver(t, `service "web" { policy = "write" } node_prefix "" { policy = "read" }`, "foo", aclConfig)

	t.Run("allowed", func(t *testing.T) {
		op := &structs.TxnServiceOp{
			Service: structs.NodeService{
				Service:        "web",
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo"),
			},
		}

		err := servicePreApply(&op.Service, authz, op.Service.FillAuthzContext)
		require.NoError(t, err)
	})

	t.Run("denied", func(t *testing.T) {
		op := &structs.TxnServiceOp{
			Service: structs.NodeService{
				Service:        "web",
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("bar"),
			},
		}

		err := servicePreApply(&op.Service, authz, op.Service.FillAuthzContext)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})
}

func TestACLResolver_MSP(t *testing.T) {
	var tokens token.Store

	d := &ACLResolverTestDelegate{
		datacenter: "dc1",
		enabled:    true,
	}
	r := newTestACLResolver(t, d, func(cfg *ACLResolverConfig) {
		cfg.Tokens = &tokens
		cfg.Config.NodeName = "foo"
	})

	mspTokens := []structs.ServiceProviderToken{
		{
			AccessorID: "6bcf0796-163f-499e-a690-656aaf8315a1",
			SecretID:   "e67edcb1-b52c-46d0-88cf-ec1e4698b577",
		},
		{
			AccessorID: "5555d784-5635-4f67-af69-05a9799f0745",
			SecretID:   "7ec82deb-46f4-408d-bc92-b89a8bd28272",
		},
	}
	tokens.UpdateServiceProviderTokens(mspTokens)

	for _, tok := range mspTokens {
		authz, err := r.ResolveToken(tok.SecretID)
		require.NoError(t, err)
		ident := authz.ACLIdentity
		require.NotNil(t, ident)
		require.True(t, structs.IsMSPTokenIdentity(ident))
		require.Equal(t, tok.AccessorID, ident.ID())
		require.NotNil(t, authz)
		require.Equal(t, acl.ManageAll(), authz.Authorizer)
	}
}

func TestResolver_resolveEnterpriseIdentityAndPolicies_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Creating:
	// - Two partitions: east, west
	insertTestPartitions(t, s1)

	insertTestPartitionACLResources(t, s1)

	// Creating:
	// - Namespace "foo" in each partition that links to ambiguously named roles and policies
	insertTestPartitionedNamespaces(t, codec)

	// Resolve namespace ACL identities from synthetic tokens with enterprise meta.
	// We should be able to fetch two distinct namespace identities, despite the ambiguous name "foo".
	testCases := []struct {
		id    string
		token structs.ACLToken
	}{
		{
			id: testPolicyEastID,
			token: structs.ACLToken{
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("east", "foo"),
			},
		},
		{
			id: testPolicyWestID,
			token: structs.ACLToken{
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("west", "foo"),
			},
		},
	}

	for _, tc := range testCases {
		identity, policies, err := s1.ACLResolver.resolveEnterpriseIdentityAndPolicies(&tc.token)
		require.NoError(t, err)
		require.Equal(t, identity.ID(), namespaceIdentityID(tc.token.Namespace, tc.token.Partition))

		require.Len(t, policies, 1)
		require.Equal(t, tc.token.Partition, policies[0].Partition)
		require.Equal(t, testAmbiguousPolicy, policies[0].Name)
		require.Equal(t, tc.id, policies[0].ID)
	}
}

func TestStructsCreateACLAuthorizationResponses(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	// The easiest place to test structs.CreateACLAuthorizationResponses is in
	// this package since the helper delegate is here and putting extensive
	// test code into structs can be problematic.

	delegate := &ACLResolverTestDelegate{
		enabled:       true,
		datacenter:    "dc1",
		legacy:        false,
		localTokens:   true,
		localPolicies: true,
		localRoles:    true,
		EnterpriseACLResolverTestDelegate: EnterpriseACLResolverTestDelegate{
			localNamespaces: true,
		},
	}

	delegate.UseTestLocalData(nil)

	r := newTestACLResolver(t, delegate, func(config *ACLResolverConfig) {
		config.Config.ACLTokenTTL = 600 * time.Second
		config.Config.ACLPolicyTTL = 30 * time.Millisecond
		config.Config.ACLRoleTTL = 30 * time.Millisecond
		config.Config.ACLDownPolicy = "extend-cache"
	})

	run := func(name string, f func(t *testing.T)) bool {
		t.Helper()
		defer func() {
			// prevent subtest bleedover
			r.cache.Purge()
			delegate.Reset()
		}()
		return t.Run(name, f)
	}

	entMeta := func(partition, namespace string) acl.EnterpriseMeta {
		return acl.EnterpriseMeta{
			Partition: partition,
			Namespace: namespace,
		}
	}

	newReq := func(t *testing.T, s string) structs.ACLAuthorizationRequest {
		parts := strings.Split(s, ":")

		if len(parts) == 2 {
			return structs.ACLAuthorizationRequest{
				Resource: acl.Resource(parts[0]),
				Access:   parts[1],
			}
		}

		res, item, access := parts[0], parts[1], parts[2]

		parts = strings.Split(item, "/")

		return structs.ACLAuthorizationRequest{
			Resource: acl.Resource(res),
			Access:   access,
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: parts[0],
				Namespace: parts[1],
			},
			Segment: parts[2],
		}

	}

	run("global management", func(t *testing.T) {
		delegate.UseTestLocalData([]interface{}{
			&structs.ACLToken{
				AccessorID: "9beeb445-b6d2-4da5-9f80-05f33908fd2e",
				SecretID:   "root",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: structs.ACLPolicyGlobalManagementID},
				},
				EnterpriseMeta: entMeta("", ""),
			},
			&structs.ACLPolicy{
				ID:             structs.ACLPolicyGlobalManagementID,
				Name:           "global-management",
				Description:    "Builtin Policy that grants unlimited access",
				Rules:          structs.ACLPolicyGlobalManagement,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: entMeta("", ""),
			},
		})
		authz, err := r.ResolveToken("root")
		require.NotNil(t, authz)
		require.NoError(t, err)
		req := []structs.ACLAuthorizationRequest{
			// global
			newReq(t, "acl:default/default/:write"),
			newReq(t, "acl:default/default/:read"),
			newReq(t, "agent:default/default/:write"),
			newReq(t, "agent:default/default/:read"),
			newReq(t, "event:default/default/:write"),
			newReq(t, "event:default/default/:read"),
			newReq(t, "intention:default/default/:write"),
			newReq(t, "intention:default/default/:read"),
			newReq(t, "key:default/default/:write"),
			newReq(t, "key:default/default/:read"),
			newReq(t, "keyring:default/default/:write"),
			newReq(t, "keyring:default/default/:read"),
			newReq(t, "node:default/default/:write"),
			newReq(t, "node:default/default/:read"),
			newReq(t, "operator:default/default/:write"),
			newReq(t, "operator:default/default/:read"),
			newReq(t, "mesh:default/default/:write"),
			newReq(t, "mesh:default/default/:read"),
			newReq(t, "query:default/default/:write"),
			newReq(t, "query:default/default/:read"),
			newReq(t, "service:default/default/:write"),
			newReq(t, "service:default/default/:read"),
			newReq(t, "session:default/default/:write"),
			newReq(t, "session:default/default/:read"),
			// some namespace
			newReq(t, "acl:default/foo/:write"),
			newReq(t, "acl:default/foo/:read"),
			newReq(t, "agent:default/foo/:write"),
			newReq(t, "agent:default/foo/:read"),
			newReq(t, "event:default/foo/:write"),
			newReq(t, "event:default/foo/:read"),
			newReq(t, "intention:default/foo/:write"),
			newReq(t, "intention:default/foo/:read"),
			newReq(t, "key:default/foo/:write"),
			newReq(t, "key:default/foo/:read"),
			newReq(t, "keyring:default/foo/:write"),
			newReq(t, "keyring:default/foo/:read"),
			newReq(t, "node:default/foo/:write"),
			newReq(t, "node:default/foo/:read"),
			newReq(t, "operator:default/foo/:write"),
			newReq(t, "operator:default/foo/:read"),
			newReq(t, "mesh:default/foo/:write"),
			newReq(t, "mesh:default/foo/:read"),
			newReq(t, "query:default/foo/:write"),
			newReq(t, "query:default/foo/:read"),
			newReq(t, "service:default/foo/:write"),
			newReq(t, "service:default/foo/:read"),
			newReq(t, "session:default/foo/:write"),
			newReq(t, "session:default/foo/:read"),
			// some partition
			newReq(t, "acl:blah/default/:write"),
			newReq(t, "acl:blah/default/:read"),
			newReq(t, "agent:blah/default/:write"),
			newReq(t, "agent:blah/default/:read"),
			newReq(t, "event:blah/default/:write"),
			newReq(t, "event:blah/default/:read"),
			newReq(t, "intention:blah/default/:write"),
			newReq(t, "intention:blah/default/:read"),
			newReq(t, "key:blah/default/:write"),
			newReq(t, "key:blah/default/:read"),
			newReq(t, "keyring:blah/default/:write"),
			newReq(t, "keyring:blah/default/:read"),
			newReq(t, "node:blah/default/:write"),
			newReq(t, "node:blah/default/:read"),
			newReq(t, "operator:blah/default/:write"),
			newReq(t, "operator:blah/default/:read"),
			newReq(t, "mesh:blah/default/:write"),
			newReq(t, "mesh:blah/default/:read"),
			newReq(t, "query:blah/default/:write"),
			newReq(t, "query:blah/default/:read"),
			newReq(t, "service:blah/default/:write"),
			newReq(t, "service:blah/default/:read"),
			newReq(t, "session:blah/default/:write"),
			newReq(t, "session:blah/default/:read"),
			// some partition in some namespace
			newReq(t, "acl:blah/foo/:write"),
			newReq(t, "acl:blah/foo/:read"),
			newReq(t, "agent:blah/foo/:write"),
			newReq(t, "agent:blah/foo/:read"),
			newReq(t, "event:blah/foo/:write"),
			newReq(t, "event:blah/foo/:read"),
			newReq(t, "intention:blah/foo/:write"),
			newReq(t, "intention:blah/foo/:read"),
			newReq(t, "key:blah/foo/:write"),
			newReq(t, "key:blah/foo/:read"),
			newReq(t, "keyring:blah/foo/:write"),
			newReq(t, "keyring:blah/foo/:read"),
			newReq(t, "node:blah/foo/:write"),
			newReq(t, "node:blah/foo/:read"),
			newReq(t, "operator:blah/foo/:write"),
			newReq(t, "operator:blah/foo/:read"),
			newReq(t, "mesh:blah/foo/:write"),
			newReq(t, "mesh:blah/foo/:read"),
			newReq(t, "query:blah/foo/:write"),
			newReq(t, "query:blah/foo/:read"),
			newReq(t, "service:blah/foo/:write"),
			newReq(t, "service:blah/foo/:read"),
			newReq(t, "session:blah/foo/:write"),
			newReq(t, "session:blah/foo/:read"),
		}
		resp, err := structs.CreateACLAuthorizationResponses(authz, req)
		require.NoError(t, err)
		require.Len(t, resp, len(req))
		for i, got := range resp {
			myReq := req[i]
			assert.Equal(t, myReq, got.ACLAuthorizationRequest)
			assert.True(t, got.Allow, "for %+v", myReq)
		}
	})
}

func TestACLResolver_AgentRecovery_Partitions(t *testing.T) {
	var tokens token.Store

	d := &ACLResolverTestDelegate{
		datacenter: "dc1",
		enabled:    true,
	}
	r := newTestACLResolver(t, d, func(cfg *ACLResolverConfig) {
		cfg.Tokens = &tokens
		cfg.Config.NodeName = "foo"
		cfg.Config.EnterpriseMeta.Partition = "ap1"
		cfg.DisableDuration = 0
	})

	tokens.UpdateAgentRecoveryToken("9a184a11-5599-459e-b71a-550e5f9a5a23", token.TokenSourceConfig)

	authz, err := r.ResolveToken("9a184a11-5599-459e-b71a-550e5f9a5a23")
	require.NoError(t, err)
	ident := authz.ACLIdentity
	require.NotNil(t, ident)
	require.Equal(t, "agent-recovery:foo", ident.ID())
	require.NotNil(t, authz)
	require.Equal(t, r.agentRecoveryAuthz, authz.Authorizer)

	t.Run("not authorized in the default partition", func(t *testing.T) {
		require.Equal(t, acl.Deny, authz.AgentWrite("foo", nil))
		require.Equal(t, acl.Deny, authz.NodeRead("bar", nil))
		require.Equal(t, acl.Deny, authz.NodeWrite("bar", nil))
	})

	t.Run("only authorized in the given partition", func(t *testing.T) {
		ctx := acl.AuthorizerContext{
			Partition: "ap1",
		}
		require.Equal(t, acl.Allow, authz.AgentWrite("foo", &ctx))
		require.Equal(t, acl.Allow, authz.NodeRead("bar", &ctx))
		require.Equal(t, acl.Deny, authz.NodeWrite("bar", &ctx))
	})
}

func TestACLResolver_Enterprise_ResolveTokenAndDefaultMeta(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// TODO(peering): use a delegate to avoid spinning up a whole server

	maybeSkipEntTest(t)
	t.Parallel()

	_, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})
	codec := rpcClient(t, srv)

	waitForLeaderEstablishment(t, srv)

	// Creating:
	// - Two partitions: east, west
	insertTestPartitions(t, srv)
	insertTestNamespaces(t, srv, "east")
	insertTestNamespaces(t, srv, "west")

	defaultToken, err := upsertTestTokenWithPolicyRulesInEntMeta(codec, testNamespaceRootToken, "dc1",
		`acl = "read"`,
		&acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
	)
	require.NoError(t, err)

	apNsToken, err := upsertTestTokenWithPolicyRulesInEntMeta(codec, testNamespaceRootToken, "dc1",
		`acl = "read"`,
		&acl.EnterpriseMeta{Partition: "east", Namespace: "foo"},
	)
	require.NoError(t, err)

	type testcase struct {
		token    string
		peerName string
		entMeta  acl.EnterpriseMeta
		expect   acl.EnterpriseMeta
	}

	cases := map[string]testcase{
		// --------------- no peer ---------------
		"no token with no peer and no request args": {
			token:    "",
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"no token with no peer and same partition but no namespace arg": {
			token:    "",
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "default", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"no token with no peer and different partition but no namespace arg": {
			token:    "",
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "default"},
		},
		"default token with no peer and no request args": {
			token:    defaultToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"default token with no peer and same partition but no namespace arg": {
			token:    defaultToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "default", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"default token with no peer and same partition and some namespace arg": {
			token:    defaultToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "default", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "bar"},
		},
		"default token with no peer and different partition but no namespace arg": {
			token:    defaultToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "default"},
		},
		"default token with no peer and different partition and some namespace arg": {
			token:    defaultToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
		},
		"partitioned and namespaced token with no peer and no request args": {
			token:    apNsToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "east", Namespace: "foo"},
		},
		"partitioned and namespaced token with no peer and same partition but no namespace arg": {
			token:    apNsToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "east", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "east", Namespace: "foo"},
		},
		"partitioned and namespaced token with no peer and same partition and some namespace arg": {
			token:    apNsToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "east", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "east", Namespace: "bar"},
		},
		"partitioned and namespaced token with no peer and different partition but no namespace arg": {
			token:    apNsToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "default"},
		},
		"partitioned and namespaced token with no peer and different partition and some namespace arg": {
			token:    apNsToken.SecretID,
			peerName: structs.DefaultPeerKeyword,
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
		},
		// --------------- with peer ---------------
		"no token with some peer and no request args": {
			token:    "",
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"no token with some peer and same partition but no namespace arg": {
			token:    "",
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "default", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"no token with some peer and different partition but no namespace arg": {
			token:    "",
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "default"},
		},
		"default token with some peer and no request args": {
			token:    defaultToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"default token with some peer and same partition but no namespace arg": {
			token:    defaultToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "default", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"default token with some peer and same partition but some namespace arg": {
			token:    defaultToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "default", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "default", Namespace: "bar"},
		},
		"default token with some peer and different partition but no namespace arg": {
			token:    defaultToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "default"},
		},
		"default token with some peer and different partition and some namespace arg": {
			token:    defaultToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
		},
		"partitioned and namespaced token with some peer and no request args": {
			token:    apNsToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "east", Namespace: "default"},
		},
		"partitioned and namespaced token with some peer and same partition but no namespace arg": {
			token:    apNsToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "east", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "east", Namespace: "default"},
		},
		"partitioned and namespaced token with some peer and same partition and some namespace arg": {
			token:    apNsToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "east", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "east", Namespace: "bar"},
		},
		"partitioned and namespaced token with some peer and different partition but no namespace arg": {
			token:    apNsToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: ""},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "default"},
		},
		"partitioned and namespaced token with some peer and different partition and some namespace arg": {
			token:    apNsToken.SecretID,
			peerName: "my-peer",
			entMeta:  acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
			expect:   acl.EnterpriseMeta{Partition: "west", Namespace: "bar"},
		},
	}

	run := func(t *testing.T, tc testcase) {
		var got acl.EnterpriseMeta
		got.Merge(&tc.entMeta)

		var authzContext acl.AuthorizerContext
		_, err := srv.ACLResolver.ResolveTokenAndDefaultMetaWithPeerName(
			tc.token,
			&got,
			tc.peerName,
			&authzContext,
		)
		require.NoError(t, err)
		require.Equal(t, tc.expect, got)
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
