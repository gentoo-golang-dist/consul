// +build consulent

package agent

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/license"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
	"github.com/hashicorp/consul/types"
	"github.com/stretchr/testify/require"
)

func (a *TestACLAgent) FeatureCheck(features license.Features, allowPrevious, emitLog bool) error {
	return nil
}

func (a *TestACLAgent) License() (*license.License, error) {
	return nil, nil
}

var (
	ruleServiceWriteFoo = `namespace "foo" { service "service" { policy = "write" } }`
	ruleServiceWriteBar = `namespace "bar" { service "service" { policy = "write" } }`
	ruleServiceWriteAll = `namespace_prefix "" { service "service" { policy = "write" } }`
	ruleServiceReadFoo  = `namespace "foo" { service "service" { policy = "read" } }`
	ruleServiceReadBar  = `namespace "bar" { service "service" { policy = "read" } }`
	ruleNodeWrite       = `node_prefix "Node" { policy = "write" }`
	ruleNodeRead        = `node_prefix "Node" { policy = "read" }`
)

func nsCatalogRules(token string) (string, error) {
	switch token {
	case "service-rw-foo":
		return ruleServiceWriteFoo, nil
	case "service-rw-bar":
		return ruleServiceWriteBar, nil
	case "service-rw-all":
		return ruleServiceWriteAll, nil
	case "service-ro-foo":
		return ruleServiceReadFoo, nil
	case "service-ro-bar":
		return ruleServiceReadBar, nil
	case "node-rw":
		return ruleNodeWrite, nil
	case "node-ro":
		return ruleNodeRead, nil
	default:
		return "", acl.ErrNotFound
	}
}

func genEnterprisePolicyProvider(t *testing.T) func(string) (acl.Authorizer, error) {
	return func(token string) (acl.Authorizer, error) {
		evaluator := sentinel.New(testutil.TestLogger(t))
		defer evaluator.Close()
		aclConfig := &acl.EnterpriseACLConfig{
			DefaultNamespaceName:  agentpb.NamespaceDefaultName,
			WildcardNamespaceName: agentpb.NamespaceWildcardName,
			Sentinel:              evaluator,
		}

		rules, err := nsCatalogRules(token)
		if err != nil {
			return nil, err
		}

		policy, err := acl.NewPolicyFromSource("", 0, rules, acl.SyntaxCurrent, aclConfig, &acl.EnterprisePolicyMeta{Namespace: agentpb.NamespaceDefaultName})
		if err != nil {
			return nil, err
		}

		return authzFromPolicy(policy, aclConfig)
	}
}

func TestACL_Enterprise_vetServiceRegister(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t))

	// Register a new service, with permission.
	err := a.vetServiceRegister("service-rw-foo", &structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	})
	require.NoError(t, err)

	// Register a new service without write privs in the correct namespace.
	err = a.vetServiceRegister("service-rw-bar", &structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	})
	require.True(t, acl.IsErrPermissionDenied(err))

	// Register a new service without write privs.
	err = a.vetServiceRegister("service-ro-foo", &structs.NodeService{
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
	err = a.vetServiceRegister("service-rw-foo", &structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	})
	require.True(t, acl.IsErrPermissionDenied(err))
}

func TestACL_Enterprise_vetServiceUpdate(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t))

	fooID := structs.NewServiceID("my-service", &structs.EnterpriseMeta{Namespace: "foo"})
	// Update a service that doesn't exist
	err := a.vetServiceUpdate("service-rw-foo", fooID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Unknown service")

	// Update with write privs
	a.State.AddService(&structs.NodeService{
		ID:             "my-service",
		Service:        "service",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}, "")

	// Should be able to update in the namespace
	err = a.vetServiceUpdate("service-rw-foo", fooID)
	require.NoError(t, err)

	// write privs for other ns don't grant access
	err = a.vetServiceUpdate("service-rw-bar", fooID)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// read privs in correct ns dont grant access
	err = a.vetServiceUpdate("service-ro-bar", fooID)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))
}

func TestACL_Enterprise_vetCheckRegister(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Register a new service check with write privs.
	err := a.vetCheckRegister("service-rw-foo", &structs.HealthCheck{
		CheckID:        types.CheckID("my-check"),
		ServiceID:      "my-service",
		ServiceName:    "service",
		EnterpriseMeta: fooMeta,
	})
	require.NoError(t, err)

	// Register a new service check without write privs in the correct namespace.
	err = a.vetCheckRegister("service-rw-bar", &structs.HealthCheck{
		CheckID:        types.CheckID("my-check"),
		ServiceID:      "my-service",
		ServiceName:    "service",
		EnterpriseMeta: fooMeta,
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// Register a new service check without write privs.
	err = a.vetCheckRegister("service-ro-foo", &structs.HealthCheck{
		CheckID:        types.CheckID("my-check"),
		ServiceID:      "my-service",
		ServiceName:    "service",
		EnterpriseMeta: fooMeta,
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))

	// Register a new node check with write privs.
	err = a.vetCheckRegister("node-rw", &structs.HealthCheck{
		CheckID: types.CheckID("my-check"),
	})
	require.NoError(t, err)

	// Register a new node check without write privs.
	err = a.vetCheckRegister("node-ro", &structs.HealthCheck{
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
	err = a.vetCheckRegister("service-rw-foo", &structs.HealthCheck{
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
	err = a.vetCheckRegister("service-rw-all", &structs.HealthCheck{
		CheckID:     types.CheckID("my-node-check"),
		ServiceID:   "my-service",
		ServiceName: "service",
	})
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))
}

func TestACL_Enterprise_vetCheckUpdate(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// Update a check that doesn't exist.
	err := a.vetCheckUpdate("node-rw", structs.NewCheckID("my-check", &fooMeta))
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
	err = a.vetCheckUpdate("service-rw-foo", structs.NewCheckID("my-service-check", &fooMeta))
	require.NoError(t, err)

	// Update service check without write privs in the correct namespace.
	err = a.vetCheckUpdate("service-rw-bar", structs.NewCheckID("my-service-check", &fooMeta))
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "not permission denied: %s", err.Error())

	// Update service check without write privs.
	err = a.vetCheckUpdate("service-ro-foo", structs.NewCheckID("my-service-check", &fooMeta))
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "not permission denied: %s", err.Error())

	// Update node check with write privs.
	a.State.AddCheck(&structs.HealthCheck{
		CheckID: types.CheckID("my-node-check"),
	}, "")
	err = a.vetCheckUpdate("node-rw", structs.NewCheckID("my-node-check", nil))
	require.NoError(t, err)

	// Update without write privs.
	err = a.vetCheckUpdate("node-ro", structs.NewCheckID("my-node-check", nil))
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))
}

func TestACL_Enterprise_filterServices(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t))

	services := make(map[structs.ServiceID]*structs.NodeService)
	require.NoError(t, a.filterServices("node-ro", &services))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// some from the default namespace
	services[structs.NewServiceID("my-service", nil)] = &structs.NodeService{ID: "my-service", Service: "service"}
	services[structs.NewServiceID("my-other", nil)] = &structs.NodeService{ID: "my-other", Service: "other"}
	// some from the foo namespace
	services[structs.NewServiceID("my-service", &fooMeta)] = &structs.NodeService{ID: "my-service", Service: "service", EnterpriseMeta: fooMeta}
	services[structs.NewServiceID("my-other", &fooMeta)] = &structs.NodeService{ID: "my-other", Service: "other", EnterpriseMeta: fooMeta}

	require.NoError(t, a.filterServices("service-ro-foo", &services))
	require.NotContains(t, services, structs.NewServiceID("my-service", nil))
	require.NotContains(t, services, structs.NewServiceID("my-other", nil))
	require.Contains(t, services, structs.NewServiceID("my-service", &fooMeta))
	require.NotContains(t, services, structs.NewServiceID("my-other", &fooMeta))
}

func TestACL_Enterprise_filterChecks(t *testing.T) {
	t.Parallel()
	a := NewTestACLAgent(t, t.Name(), TestACLConfig(), genEnterprisePolicyProvider(t))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	checks := make(map[structs.CheckID]*structs.HealthCheck)
	require.NoError(t, a.filterChecks("node-ro", &checks))

	checks[structs.NewCheckID("my-node", nil)] = &structs.HealthCheck{}
	checks[structs.NewCheckID("my-service", nil)] = &structs.HealthCheck{ServiceName: "service"}
	checks[structs.NewCheckID("my-other", nil)] = &structs.HealthCheck{ServiceName: "other"}
	checks[structs.NewCheckID("my-service", &fooMeta)] = &structs.HealthCheck{ServiceName: "service", EnterpriseMeta: fooMeta}
	checks[structs.NewCheckID("my-other", &fooMeta)] = &structs.HealthCheck{ServiceName: "other", EnterpriseMeta: fooMeta}
	require.NoError(t, a.filterChecks("service-ro-foo", &checks))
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
	require.NoError(t, a.filterChecks("node-ro", &checks))
	require.Contains(t, checks, structs.NewCheckID("my-node", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-service", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-other", nil))
	require.NotContains(t, checks, structs.NewCheckID("my-service", &fooMeta))
	require.NotContains(t, checks, structs.NewCheckID("my-other", &fooMeta))

}
