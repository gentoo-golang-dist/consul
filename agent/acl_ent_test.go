//go:build consulent
// +build consulent

package agent

import (
	"testing"

	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
	"github.com/hashicorp/consul/types"
)

func (a *TestACLAgent) NotifyLicenseUpdate() {
	return
}

func (a *TestACLAgent) LicenseCheck() {}

var (
	ruleServiceWriteFoo = `namespace "foo" { service "service" { policy = "write" } }`
	ruleServiceWriteBar = `namespace "bar" { service "service" { policy = "write" } }`
	ruleServiceWriteAll = `namespace_prefix "" { service "service" { policy = "write" } }`
	ruleServiceReadFoo  = `namespace "foo" { service "service" { policy = "read" } }`
	ruleServiceReadBar  = `namespace "bar" { service "service" { policy = "read" } }`
	ruleNodeWrite       = `node_prefix "Node" { policy = "write" }`
	ruleNodeRead        = `node_prefix "Node" { policy = "read" }`
	ruleNodeReadAll     = `partition_prefix "" { node_prefix "Node" { policy = "read" } }`
	ruleNodeReadAlpha   = `partition "alpha" { node_prefix "Node" { policy = "read" } }`
	ruleNodeReadBeta    = `partition "beta" { node_prefix "Node" { policy = "read" } }`

	serviceRWFooSecret  = "ef67ad6e-b2dc-44e1-a133-18ba3076c352"
	serviceRWBarSecret  = "8c8ea2c9-a807-49f1-9629-abe1d11f3127"
	serviceRWAllSecret  = "81926f3f-3d78-46ee-8fa1-8cff41300ea5"
	serviceROFooSecret  = "15f78828-835d-4f2d-aaf0-191a955b0451"
	serviceROBarSecret  = "a6d6d434-2981-4d8d-b95b-3a20db534e3b"
	nodeReadAllSecret   = "64b9077d-e97e-4997-8db6-3eb8bb1bca47"
	nodeReadAlphaSecret = "641db5bf-a09b-48c1-af88-c5a58260f7af"
	nodeReadBetaSecret  = "e0480f37-4e9c-4511-9bf1-9b47e2c04ef8"

	testNSTokens = map[string]testToken{
		nodeReadAllSecret: {
			token: structs.ACLToken{
				AccessorID: "61c3c2a3-62cf-4b22-8ded-624a574fa3e8",
				SecretID:   nodeReadAllSecret,
			},
			rules: ruleNodeReadAll,
		},
		nodeReadAlphaSecret: {
			token: structs.ACLToken{
				AccessorID: "dadec3a0-7f00-4f83-8e21-f4f3b14da8c4",
				SecretID:   nodeReadAlphaSecret,
			},
			rules: ruleNodeReadAlpha,
		},
		nodeReadBetaSecret: {
			token: structs.ACLToken{
				AccessorID: "b1effcf7-2b4c-4485-8da3-eda27b1824a7",
				SecretID:   nodeReadBetaSecret,
			},
			rules: ruleNodeReadBeta,
		},
		serviceRWFooSecret: {
			token: structs.ACLToken{
				AccessorID: "58155ae6-f6f2-4e0e-b601-10b87aeb17b6",
				SecretID:   serviceRWFooSecret,
			},
			rules: ruleServiceWriteFoo,
		},
		serviceRWBarSecret: {
			token: structs.ACLToken{
				AccessorID: "f873f329-fb87-4d76-aec2-8c2411b25951",
				SecretID:   serviceRWBarSecret,
			},
			rules: ruleServiceWriteBar,
		},
		serviceRWAllSecret: {
			token: structs.ACLToken{
				AccessorID: "688e5029-e9ef-47f5-ad77-4a5f19a8be2b",
				SecretID:   serviceRWAllSecret,
			},
			rules: ruleServiceWriteAll,
		},
		serviceROFooSecret: {
			token: structs.ACLToken{
				AccessorID: "056fde89-cc00-49da-8b94-2c56ee6a83e6",
				SecretID:   serviceROFooSecret,
			},
			rules: ruleServiceReadFoo,
		},
		serviceROBarSecret: {
			token: structs.ACLToken{
				AccessorID: "ff440b49-2883-4e5f-bf95-1870e055c7b5",
				SecretID:   serviceROBarSecret,
			},
			rules: ruleServiceReadBar,
		},
		nodeRWSecret: {
			token: structs.ACLToken{
				AccessorID: "043960a9-d0d5-486f-bab5-556e01c33c0d",
				SecretID:   nodeRWSecret,
			},
			rules: ruleNodeWrite,
		},
		nodeROSecret: {
			token: structs.ACLToken{
				AccessorID: "9d54fbe2-4e8b-427b-83b4-b1672598722d",
				SecretID:   nodeROSecret,
			},
			rules: ruleNodeRead,
		},
	}
)

// TODO: this function name is confusing
func nsCatalogRules(token string) (structs.ACLIdentity, string, error) {
	tok, ok := testNSTokens[token]
	if !ok {
		return nil, "", acl.ErrNotFound
	}

	return &tok.token, tok.rules, nil
}

func genEnterprisePolicyProvider(t *testing.T) func(string) (structs.ACLIdentity, acl.Authorizer, error) {
	// TODO(partitions): audit this to make sure it's sufficiently partition-aware to test appropriately
	return func(token string) (structs.ACLIdentity, acl.Authorizer, error) {
		logger := testutil.Logger(t)
		evaluator := sentinel.New(logger)
		defer evaluator.Close()
		aclConfig := &acl.Config{
			EnterpriseConfig: acl.EnterpriseConfig{
				DefaultPartitionName:  pbpartition.DefaultName,
				DefaultNamespaceName:  pbnamespace.DefaultName,
				WildcardNamespaceName: pbnamespace.WildcardName,
				Sentinel:              evaluator,
			},
		}

		identity, rules, err := nsCatalogRules(token)
		if err != nil {
			return nil, nil, err
		}

		policy, err := acl.NewPolicyFromSource(rules, acl.SyntaxCurrent, aclConfig, &acl.EnterprisePolicyMeta{
			Namespace: pbnamespace.DefaultName,
			Partition: pbpartition.DefaultName,
		})
		if err != nil {
			return nil, nil, err
		}

		authz, err := authzFromPolicy(policy, aclConfig)
		return identity, authz, err
	}
}

func TestACL_Enterprise_vetServiceRegister(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t), nil)

	// Register a new service, with permission.
	err := a.vetServiceRegister(serviceRWFooSecret, &structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	})
	require.NoError(t, err)

	// Register a new service without write privs in the correct namespace.
	err = a.vetServiceRegister(serviceRWBarSecret, &structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	})
	require.True(t, acl.IsErrPermissionDenied(err))

	// Register a new service without write privs.
	err = a.vetServiceRegister(serviceROFooSecret, &structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	})
	require.True(t, acl.IsErrPermissionDenied(err))

	// Try to register over a service without write privs to the existing
	// service.
	a.State.AddService(&structs.NodeService{
		ID:             "my-service",
		Service:        "other",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}, "")
	err = a.vetServiceRegister(serviceRWFooSecret, &structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	})
	require.True(t, acl.IsErrPermissionDenied(err))
}

func TestACL_Enterprise_vetServiceUpdateWithAuthorizer(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t), nil)

	vetServiceUpdate := func(token string, serviceID structs.ServiceID) error {
		authz, err := a.delegate.ResolveTokenAndDefaultMeta(token, nil, nil)
		if err != nil {
			return err
		}

		return a.vetServiceUpdateWithAuthorizer(authz, serviceID)
	}

	fooID := structs.NewServiceID("my-service", &structs.EnterpriseMeta{Namespace: "foo"})
	// Update a service that doesn't exist
	err := vetServiceUpdate(serviceRWFooSecret, fooID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Unknown service")

	// Update with write privs
	a.State.AddService(&structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}, "")

	// Should be able to update in the namespace
	err = vetServiceUpdate(serviceRWFooSecret, fooID)
	require.NoError(t, err)

	// write privs for other ns don't grant access
	err = vetServiceUpdate(serviceRWBarSecret, fooID)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// read privs in correct ns dont grant access
	err = vetServiceUpdate(serviceROBarSecret, fooID)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))
}

func TestACL_Enterprise_vetCheckRegisterWithAuthorizer(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t), nil)

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	vetCheckRegister := func(token string, check *structs.HealthCheck) error {
		authz, err := a.delegate.ResolveTokenAndDefaultMeta(token, nil, nil)
		if err != nil {
			return err
		}
		return a.vetCheckRegisterWithAuthorizer(authz, check)
	}

	// Register a new service check with write privs.
	err := vetCheckRegister(serviceRWFooSecret, &structs.HealthCheck{
		CheckID:        types.CheckID("my-check"),
		ServiceID:      "my-service",
		ServiceName:    "service",
		EnterpriseMeta: fooMeta,
	})
	require.NoError(t, err)

	// Register a new service check without write privs in the correct namespace.
	err = vetCheckRegister(serviceRWBarSecret, &structs.HealthCheck{
		CheckID:        types.CheckID("my-check"),
		ServiceID:      "my-service",
		ServiceName:    "service",
		EnterpriseMeta: fooMeta,
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// Register a new service check without write privs.
	err = vetCheckRegister(serviceROFooSecret, &structs.HealthCheck{
		CheckID:        types.CheckID("my-check"),
		ServiceID:      "my-service",
		ServiceName:    "service",
		EnterpriseMeta: fooMeta,
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// Register a new node check with write privs.
	err = vetCheckRegister(nodeRWSecret, &structs.HealthCheck{
		CheckID: types.CheckID("my-check"),
	})
	require.NoError(t, err)

	// Register a new node check without write privs.
	err = vetCheckRegister(nodeROSecret, &structs.HealthCheck{
		CheckID: types.CheckID("my-check"),
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// Try to register over a service check without write privs to the
	// existing service.
	a.State.AddService(&structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: fooMeta,
	}, "")
	a.State.AddCheck(&structs.HealthCheck{
		CheckID:        types.CheckID("my-check"),
		ServiceID:      "my-service",
		ServiceName:    "other",
		EnterpriseMeta: fooMeta,
	}, "")
	err = vetCheckRegister(serviceRWFooSecret, &structs.HealthCheck{
		CheckID:     types.CheckID("my-check"),
		ServiceID:   "my-service",
		ServiceName: "service",
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// Try to register over a node check without write privs to the node.
	a.State.AddCheck(&structs.HealthCheck{
		CheckID: types.CheckID("my-node-check"),
	}, "")
	err = vetCheckRegister(serviceRWAllSecret, &structs.HealthCheck{
		CheckID:     types.CheckID("my-node-check"),
		ServiceID:   "my-service",
		ServiceName: "service",
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "Actual Error: %v", err)
}

func TestACL_Enterprise_vetCheckUpdateWithAuthorizer(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t), nil)

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	vetCheckUpdate := func(token string, checkID structs.CheckID) error {
		authz, err := a.delegate.ResolveTokenAndDefaultMeta(token, nil, nil)
		if err != nil {
			return err
		}

		return a.vetCheckUpdateWithAuthorizer(authz, checkID)
	}

	// Update a check that doesn't exist.
	err := vetCheckUpdate(nodeRWSecret, structs.NewCheckID("my-check", &fooMeta))
	require.Error(t, err)
	require.Contains(t, err.Error(), "Unknown check")

	// Update service check with write privs.
	a.State.AddService(&structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: fooMeta,
	}, "")
	a.State.AddCheck(&structs.HealthCheck{
		CheckID:        types.CheckID("my-service-check"),
		ServiceID:      "my-service",
		ServiceName:    "service",
		EnterpriseMeta: fooMeta,
	}, "")
	err = vetCheckUpdate(serviceRWFooSecret, structs.NewCheckID("my-service-check", &fooMeta))
	require.NoError(t, err)

	// Update service check without write privs in the correct namespace.
	err = vetCheckUpdate(serviceRWBarSecret, structs.NewCheckID("my-service-check", &fooMeta))
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "not permission denied: %s", err.Error())

	// Update service check without write privs.
	err = vetCheckUpdate(serviceROFooSecret, structs.NewCheckID("my-service-check", &fooMeta))
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "not permission denied: %s", err.Error())

	// Update node check with write privs.
	a.State.AddCheck(&structs.HealthCheck{
		CheckID: types.CheckID("my-node-check"),
	}, "")
	err = vetCheckUpdate(nodeRWSecret, structs.NewCheckID("my-node-check", nil))
	require.NoError(t, err)

	// Update without write privs.
	err = vetCheckUpdate(nodeROSecret, structs.NewCheckID("my-node-check", nil))
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))
}

func TestACL_Enterprise_filterServicesWithAuthorizer(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t), nil)

	filterServices := func(token string, services *map[structs.ServiceID]*structs.NodeService) error {
		authz, err := a.delegate.ResolveTokenAndDefaultMeta(token, nil, nil)
		if err != nil {
			return err
		}

		return a.filterServicesWithAuthorizer(authz, services)
	}

	services := make(map[structs.ServiceID]*structs.NodeService)
	require.NoError(t, filterServices(nodeROSecret, &services))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// some from the default namespace
	services[structs.NewServiceID("my-service", nil)] = &structs.NodeService{ID: "my-service", Service: "service"}
	services[structs.NewServiceID("my-other", nil)] = &structs.NodeService{ID: "my-other", Service: "other"}
	// some from the foo namespace
	services[structs.NewServiceID("my-service", &fooMeta)] = &structs.NodeService{ID: "my-service", Service: "service", EnterpriseMeta: fooMeta}
	services[structs.NewServiceID("my-other", &fooMeta)] = &structs.NodeService{ID: "my-other", Service: "other", EnterpriseMeta: fooMeta}

	require.NoError(t, filterServices(serviceROFooSecret, &services))
	require.NotContains(t, services, structs.NewServiceID("my-service", nil))
	require.NotContains(t, services, structs.NewServiceID("my-other", nil))
	require.Contains(t, services, structs.NewServiceID("my-service", &fooMeta))
	require.NotContains(t, services, structs.NewServiceID("my-other", &fooMeta))
}

func TestACL_Enterprise_filterChecksWithAuthorizer(t *testing.T) {
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t), nil)

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	filterChecks := func(token string, checks *map[structs.CheckID]*structs.HealthCheck) error {
		authz, err := a.delegate.ResolveTokenAndDefaultMeta(token, nil, nil)
		if err != nil {
			return err
		}

		return a.filterChecksWithAuthorizer(authz, checks)
	}

	checks := make(map[structs.CheckID]*structs.HealthCheck)
	require.NoError(t, filterChecks(nodeROSecret, &checks))

	checks[structs.NewCheckID("my-node", nil)] = &structs.HealthCheck{}
	checks[structs.NewCheckID("my-service", nil)] = &structs.HealthCheck{ServiceName: "service"}
	checks[structs.NewCheckID("my-other", nil)] = &structs.HealthCheck{ServiceName: "other"}
	checks[structs.NewCheckID("my-service", &fooMeta)] = &structs.HealthCheck{ServiceName: "service", EnterpriseMeta: fooMeta}
	checks[structs.NewCheckID("my-other", &fooMeta)] = &structs.HealthCheck{ServiceName: "other", EnterpriseMeta: fooMeta}
	require.NoError(t, filterChecks(serviceROFooSecret, &checks))
	require.NotContains(t, checks, structs.NewCheckID("my-node", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-service", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-other", nil))
	require.Contains(t, checks, structs.NewCheckID("my-service", &fooMeta))
	require.NotContains(t, checks, structs.NewCheckID("my-other", &fooMeta))

	checks[structs.NewCheckID("my-node", nil)] = &structs.HealthCheck{}
	checks[structs.NewCheckID("my-service", nil)] = &structs.HealthCheck{ServiceName: "service"}
	checks[structs.NewCheckID("my-other", nil)] = &structs.HealthCheck{ServiceName: "other"}
	checks[structs.NewCheckID("my-service", &fooMeta)] = &structs.HealthCheck{ServiceName: "service", EnterpriseMeta: fooMeta}
	checks[structs.NewCheckID("my-other", &fooMeta)] = &structs.HealthCheck{ServiceName: "other", EnterpriseMeta: fooMeta}
	require.NoError(t, filterChecks(nodeROSecret, &checks))
	require.Contains(t, checks, structs.NewCheckID("my-node", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-service", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-other", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-service", &fooMeta))
	require.NotContains(t, checks, structs.NewCheckID("my-other", &fooMeta))
}

func TestACL_Enterprise_filterMembers(t *testing.T) {
	t.Parallel()

	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t), nil)

	makeMember := func(name, partition string) serf.Member {
		if partition == "" || partition == "default" {
			return serf.Member{Name: name}
		}
		return serf.Member{
			Name: name,
			Tags: map[string]string{
				"ap": partition,
			},
		}
	}

	makeMembers := func() []serf.Member {
		return []serf.Member{
			makeMember("Node 1", ""),
			makeMember("Nope", ""),
			makeMember("Node 2", ""),

			makeMember("Node 1", "alpha"),
			makeMember("Nope", "alpha"),
			makeMember("Node 2", "alpha"),

			makeMember("Node 1", "beta"),
			makeMember("Nope", "beta"),
			makeMember("Node 2", "beta"),
		}
	}

	t.Run("all partitions", func(t *testing.T) {
		members := makeMembers()
		require.NoError(t, a.filterMembers(nodeReadAllSecret, &members))
		require.Len(t, members, 6)
		require.Equal(t, []serf.Member{
			makeMember("Node 1", ""),
			makeMember("Node 2", ""),
			makeMember("Node 1", "alpha"),
			makeMember("Node 2", "alpha"),
			makeMember("Node 1", "beta"),
			makeMember("Node 2", "beta"),
		}, members)
	})
	t.Run("default partition only", func(t *testing.T) {
		members := makeMembers()
		require.NoError(t, a.filterMembers(nodeROSecret, &members))
		require.Len(t, members, 2)
		require.Equal(t, []serf.Member{
			makeMember("Node 1", ""),
			makeMember("Node 2", ""),
		}, members)
	})
	t.Run("alpha partition only", func(t *testing.T) {
		members := makeMembers()
		require.NoError(t, a.filterMembers(nodeReadAlphaSecret, &members))
		require.Len(t, members, 2)
		require.Equal(t, []serf.Member{
			makeMember("Node 1", "alpha"),
			makeMember("Node 2", "alpha"),
		}, members)
	})
	t.Run("beta partition only", func(t *testing.T) {
		members := makeMembers()
		require.NoError(t, a.filterMembers(nodeReadBetaSecret, &members))
		require.Len(t, members, 2)
		require.Equal(t, []serf.Member{
			makeMember("Node 1", "beta"),
			makeMember("Node 2", "beta"),
		}, members)
	})
}
