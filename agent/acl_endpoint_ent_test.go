//go:build consulent

package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod/testauth"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
)

//
// Testing Notes:
//
// The tests contained in this file are by no means exhaustive of the various endpoints under the v1/acl prefix.
// Most of the tests for these endpoints live in acl_endpoint_test.go. The tests in this file are intended to
// test enterprise specific functionality of these endpoints which at the time of writing this is just their
// handling of namespaces. Additionally not all possible namespace related edge cases are being handled. These
// endpoints are mostly just thin wrappers around are internal RPC API so these tests really just want to ensure
// that the RPC will be setup appropriately (parse the enterprise meta appropriately)
//
// Things deferred to RPC testing are:
//   - authorization / permission denied errors
//   - most error conditions such as trying to link to a policy an another namespace.
//
//

// upsertTestPolicy creates a policy for testing purposes
func upsertTestPolicy(rpc rpcFn, secret string, datacenter string) (*structs.ACLPolicy, error) {
	return upsertTestPolicyWithRules(rpc, secret, datacenter, "")
}

func upsertTestPolicyWithRules(rpc rpcFn, secret string, datacenter string, rules string) (*structs.ACLPolicy, error) {
	return upsertTestCustomizedPolicy(rpc, secret, datacenter, func(policy *structs.ACLPolicy) {
		policy.Rules = rules
	})
}

func upsertTestCustomizedPolicy(rpc rpcFn, secret string, datacenter string, modify func(policy *structs.ACLPolicy)) (*structs.ACLPolicy, error) {
	// Make sure test policies can't collide
	policyUnq, err := uuid.GenerateUUID()
	if err != nil {
		return nil, err
	}

	arg := structs.ACLPolicySetRequest{
		Datacenter: datacenter,
		Policy: structs.ACLPolicy{
			Name: fmt.Sprintf("test-policy-%s", policyUnq),
		},
		WriteRequest: structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&arg.Policy)
	}

	var out structs.ACLPolicy

	err = rpc(context.Background(), "ACL.PolicySet", &arg, &out)

	if err != nil {
		return nil, err
	}

	if out.ID == "" {
		return nil, fmt.Errorf("ID is nil: %v", out)
	}

	return &out, nil
}

// upsertTestToken creates a token for testing purposes
func upsertTestToken(rpc rpcFn, secret, datacenter string, modify func(token *structs.ACLToken)) (*structs.ACLToken, error) {
	arg := structs.ACLTokenSetRequest{
		Datacenter: datacenter,
		ACLToken: structs.ACLToken{
			Description: "User token",
			Local:       false,
			Policies:    nil,
		},
		WriteRequest: structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&arg.ACLToken)
	}

	var out structs.ACLToken

	err := rpc(context.Background(), "ACL.TokenSet", &arg, &out)

	if err != nil {
		return nil, err
	}

	if out.AccessorID == "" {
		return nil, fmt.Errorf("AccessorID is nil: %v", out)
	}

	return &out, nil
}

func upsertTestTokenWithPolicyRules(rpc rpcFn, secret, datacenter, rules string) (*structs.ACLToken, error) {
	policy, err := upsertTestPolicyWithRules(rpc, secret, datacenter, rules)
	if err != nil {
		return nil, err
	}

	token, err := upsertTestToken(rpc, secret, datacenter, func(token *structs.ACLToken) {
		token.Policies = []structs.ACLTokenPolicyLink{{ID: policy.ID}}
	})
	if err != nil {
		return nil, err
	}

	return token, nil
}

func upsertTestNamespace(rpc rpcFn, secret, datacenter, name string, modify func(ns *pbnamespace.Namespace)) (*pbnamespace.Namespace, error) {
	return upsertTestNamespaceInPartition(rpc, secret, datacenter, name, pbpartition.DefaultName, modify)
}

func upsertTestNamespaceInPartition(rpc rpcFn, secret, datacenter, name, partition string, modify func(ns *pbnamespace.Namespace)) (*pbnamespace.Namespace, error) {
	arg := pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name:      name,
			Partition: partition,
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: datacenter},
		WriteRequest:     &pbcommon.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(arg.Namespace)
	}

	var out pbnamespace.Namespace

	err := rpc(context.Background(), "Namespace.Write", &arg, &out)

	if err != nil {
		return nil, err
	}

	return &out, nil
}

func upsertTestSamenessGroup(rpc rpcFn, secret, sgName, sgPartition, datacenter string, members []structs.SamenessGroupMember,
	modify func(structs.ConfigEntry)) (structs.ConfigEntry, error) {
	entry := &structs.SamenessGroupConfigEntry{
		Name:               sgName,
		EnterpriseMeta:     acl.EnterpriseMeta{Partition: sgPartition},
		Members:            members,
		DefaultForFailover: true,
	}

	arg := structs.ConfigEntryRequest{
		Op:           structs.ConfigEntryUpsert,
		Datacenter:   datacenter,
		Entry:        entry,
		WriteRequest: structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(entry)
	}

	var reply bool

	err := rpc(context.Background(), "ConfigEntry.Apply", &arg, &reply)

	if err != nil {
		return nil, err
	}

	return entry, nil
}

func upsertTestPartition(rpcClient pbpartition.PartitionServiceClient, secret, name string, modify func(ns *pbpartition.Partition)) (*pbpartition.Partition, error) {
	arg := pbpartition.PartitionWriteRequest{
		Partition:    &pbpartition.Partition{Name: name},
		WriteRequest: &pbcommon.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(arg.Partition)
	}

	var out *pbpartition.Partition
	out, err := rpcClient.Write(context.TODO(), &arg)

	if err != nil {
		return nil, err
	}

	return out, nil
}

// upsertTestRole creates a role for testing purposes
func upsertTestRole(rpc rpcFn, initialManagementToken string, datacenter string) (*structs.ACLRole, error) {
	return upsertTestCustomizedRole(rpc, initialManagementToken, datacenter, nil)
}

func upsertTestCustomizedRole(rpc rpcFn, initialManagementToken string, datacenter string, modify func(role *structs.ACLRole)) (*structs.ACLRole, error) {
	// Make sure test roles can't collide
	roleUnq, err := uuid.GenerateUUID()
	if err != nil {
		return nil, err
	}

	arg := structs.ACLRoleSetRequest{
		Datacenter: datacenter,
		Role: structs.ACLRole{
			Name: fmt.Sprintf("test-role-%s", roleUnq),
		},
		WriteRequest: structs.WriteRequest{Token: initialManagementToken},
	}

	if modify != nil {
		modify(&arg.Role)
	}

	var out structs.ACLRole

	err = rpc(context.Background(), "ACL.RoleSet", &arg, &out)

	if err != nil {
		return nil, err
	}

	if out.ID == "" {
		return nil, fmt.Errorf("ID is nil: %v", out)
	}

	return &out, nil
}

func TestACLEndpoint_Enterprise_TokenRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	fooACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	nsToken, err := upsertTestToken(a.RPC, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
	})
	require.NoError(t, err)

	t.Run("namespaced-token", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/token/"+nsToken.AccessorID, nil)
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCRUD(resp, req)

		// validate the response
		require.NoError(t, err)
		token, ok := raw.(*structs.ACLToken)

		// validate the token
		require.True(t, ok)
		require.Equal(t, nsToken, token)
	})

	t.Run("namespaced-token-redacted", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/acl/token/"+nsToken.AccessorID+"?ns=foo", nil)
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCRUD(resp, req)

		// validate the response meta
		require.NoError(t, err)
		token, ok := raw.(*structs.ACLToken)

		// validate the token
		require.True(t, ok)
		expected := &structs.ACLToken{}
		*expected = *nsToken
		expected.SecretID = "<hidden>"
		require.Equal(t, expected, token)
	})

	t.Run("namespaced-token-not-found", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/acl/token/"+nsToken.AccessorID+"?ns=default", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCRUD(resp, req)

		// validate the response
		require.Nil(t, raw)
		require.Error(t, err)
		require.ErrorContains(t, err, "token not found in namespace")
	})

	t.Run("namespaced-retrieve-by-secret", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/acl/token/self", nil)
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenSelf(resp, req)

		// validate the response
		require.NoError(t, err)
		token, ok := raw.(*structs.ACLToken)

		// validate the token
		require.True(t, ok)
		require.Equal(t, fooACLRead, token)
	})
}

func TestACLEndpoint_Enterprise_TokenClone(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	nsToken, err := upsertTestToken(a.RPC, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
	})
	require.NoError(t, err)

	t.Run("namespaced-token-not-found", func(t *testing.T) {
		body := &structs.ACLToken{
			Description: "cloned",
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/token/"+nsToken.AccessorID+"/clone", jsonBody(body))
		req.Header.Add("X-Consul-Token", barACLWrite.SecretID)
		req.Header.Add("X-Consul-Namespace", "bar")
		resp := httptest.NewRecorder()

		// make the request
		_, err := a.srv.ACLTokenClone(resp, req, nsToken.AccessorID)

		// validate the response
		require.Error(t, err)
		require.ErrorContains(t, err, "token not found in namespace")
	})

	t.Run("namespace-copy", func(t *testing.T) {
		body := &structs.ACLToken{
			AccessorID:     nsToken.AccessorID,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/token/"+nsToken.AccessorID+"/clone", jsonBody(body))
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenClone(resp, req, nsToken.AccessorID)

		// validate the response
		require.NoError(t, err)
		token, ok := raw.(*structs.ACLToken)

		// validate the token
		require.True(t, ok)
		require.NotEmpty(t, token.AccessorID)
		require.Equal(t, "foo", token.Namespace)
	})
}

func TestACLEndpoint_Enterprise_TokenSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	bazACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "baz" { acl = "write" }`)
	require.NoError(t, err)

	testRole, err := upsertTestRole(a.RPC, TestDefaultInitialManagementToken, "dc1")
	require.NoError(t, err)
	require.Equal(t, "default", testRole.EnterpriseMeta.NamespaceOrDefault())

	t.Run("namespace-not-found", func(t *testing.T) {
		body := &structs.ACLToken{
			TemplatedPolicies: []*structs.ACLTemplatedPolicy{
				{TemplateName: api.ACLTemplatedPolicyServiceName, TemplateVariables: &structs.ACLTemplatedPolicyVariables{Name: "foo"}},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "baz"},
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/token", jsonBody(body))
		req.Header.Add("X-Consul-Token", bazACLWrite.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCreate(resp, req)

		require.Nil(t, raw)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"baz\" does not exist")
	})

	t.Run("success", func(t *testing.T) {
		body := &structs.ACLToken{
			TemplatedPolicies: []*structs.ACLTemplatedPolicy{
				{TemplateName: api.ACLTemplatedPolicyServiceName, TemplateVariables: &structs.ACLTemplatedPolicyVariables{Name: "foo"}},
			},
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/token?ns=foo", jsonBody(body))
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCreate(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		token, ok := raw.(*structs.ACLToken)
		require.True(t, ok)
		require.NotEmpty(t, token.AccessorID)
		require.NotEmpty(t, token.SecretID)
		require.Equal(t, "foo", token.EnterpriseMeta.Namespace)
	})

	t.Run("ns-in-body", func(t *testing.T) {
		body := &structs.ACLToken{
			TemplatedPolicies: []*structs.ACLTemplatedPolicy{
				{TemplateName: api.ACLTemplatedPolicyServiceName, TemplateVariables: &structs.ACLTemplatedPolicyVariables{Name: "foo"}},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/token", jsonBody(body))
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCreate(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		token, ok := raw.(*structs.ACLToken)
		require.True(t, ok)
		require.NotEmpty(t, token.AccessorID)
		require.NotEmpty(t, token.SecretID)
		require.Equal(t, "foo", token.EnterpriseMeta.Namespace)
	})
}

func TestACLEndpoint_Enterprise_TokenDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)
	barACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "write" }`)
	require.NoError(t, err)

	nsToken, err := upsertTestToken(a.RPC, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
	})
	require.NoError(t, err)

	t.Run("token-not-in-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("DELETE", "/v1/acl/token/"+nsToken.AccessorID, nil)
		req.Header.Add("X-Consul-Namespace", "bar")
		req.Header.Add("X-Consul-Token", barACLWrite.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCRUD(resp, req)

		require.Error(t, err)
		require.ErrorContains(t, err, "Cannot find token to delete")
		require.Nil(t, raw)

		// validate that nothing was actually deleted

		req, _ = http.NewRequest("GET", "/v1/acl/token/"+nsToken.AccessorID, nil)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		resp = httptest.NewRecorder()

		// make the request
		raw, err = a.srv.ACLTokenCRUD(resp, req)
		require.NoError(t, err)
		require.NotNil(t, raw)
	})

	t.Run("delete", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("DELETE", "/v1/acl/token/"+nsToken.AccessorID, nil)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenCRUD(resp, req)

		require.NoError(t, err)
		require.Equal(t, true, raw)

		req, _ = http.NewRequest("GET", "/v1/acl/token/"+nsToken.AccessorID, nil)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		resp = httptest.NewRecorder()

		// make the request
		_, err = a.srv.ACLTokenCRUD(resp, req)
		require.Error(t, err)
		require.ErrorContains(t, err, "token not found in namespace")
	})
}

func TestACLEndpoint_Enterprise_TokenList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	for i := 0; i < 5; i++ {
		_, err := upsertTestToken(a.RPC, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
			token.Namespace = "foo"
		})
		require.NoError(t, err)
	}

	fooACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)
	barACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("all-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens", nil)
		req.Header.Add("X-Consul-Namespace", "*")
		req.Header.Add("X-Consul-Token", barACLRead.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		require.NoError(t, err)
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		require.Empty(t, tokens)
	})

	t.Run("all-tokens", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens", nil)
		req.Header.Add("X-Consul-Namespace", "*")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		require.NoError(t, err)
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		require.Len(t, tokens, 9)
	})

	t.Run("namespace-tokens", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens", nil)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		require.NoError(t, err)
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		require.Len(t, tokens, 5)
	})
}

func TestACLEndpoint_Enterprise_PolicyRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	t.Run("not-found-in-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/policy/"+fooPolicy.ID, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "default")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyCRUD(resp, req)

		// validate the response
		require.Error(t, err)
		require.ErrorContains(t, err, "Requested policy not found in namespace")
		require.Nil(t, raw)
	})

	t.Run("success", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/policy/"+fooPolicy.ID, nil)
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyCRUD(resp, req)

		// validate the response
		require.NoError(t, err)
		policy, ok := raw.(*structs.ACLPolicy)

		// validate the token
		require.True(t, ok)
		require.Equal(t, fooPolicy, policy)
	})
}

func TestACLEndpoint_Enterprise_PolicySet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)

	t.Run("no-such-namespace", func(t *testing.T) {
		policy := &structs.ACLPolicy{
			Name:  "global-management",
			Rules: `namespace "food" {acl = "read"}`,
		}
		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/policy", jsonBody(policy))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "food")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyCreate(resp, req)

		// validate the response
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
		require.Nil(t, raw)
	})

	t.Run("success", func(t *testing.T) {
		policy := &structs.ACLPolicy{
			Name:  "global-management",
			Rules: `namespace "foo" {acl = "read"}`,
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/policy", jsonBody(policy))
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyCreate(resp, req)

		// validate the response
		require.NoError(t, err)
		require.NotNil(t, raw)

		policy, ok := raw.(*structs.ACLPolicy)
		require.True(t, ok)
		require.Equal(t, "foo", policy.Namespace)
	})

	t.Run("ns-in-body", func(t *testing.T) {
		policy := &structs.ACLPolicy{
			Name:           "more-policy",
			Rules:          `namespace "foo" {acl = "read"}`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/policy", jsonBody(policy))
		req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyCreate(resp, req)

		// validate the response
		require.NoError(t, err)
		require.NotNil(t, raw)

		policy, ok := raw.(*structs.ACLPolicy)
		require.True(t, ok)
		require.Equal(t, "foo", policy.Namespace)
	})
}

func TestACLEndpoint_Enterprise_PolicyDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)

	fooPolicy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
	})
	require.NoError(t, err)

	// setup the request
	req, _ := http.NewRequest("DELETE", "/v1/acl/policy/"+fooPolicy.ID, nil)
	req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp := httptest.NewRecorder()

	// make the request
	raw, err := a.srv.ACLPolicyCRUD(resp, req)

	// validate the response
	require.NoError(t, err)
	require.Equal(t, true, raw)

	// setup the request
	req, _ = http.NewRequest("GET", "/v1/acl/policy/"+fooPolicy.ID, nil)
	req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp = httptest.NewRecorder()

	// make the request
	raw, err = a.srv.ACLPolicyCRUD(resp, req)

	// validate the response
	require.Error(t, err)
	require.ErrorContains(t, err, "Requested policy not found in namespace")
	require.Nil(t, raw)
}

func TestACLEndpoint_Enterprise_PolicyList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "bar", nil)
	require.NoError(t, err)

	_, err = upsertTestCustomizedPolicy(a.RPC, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedPolicy(a.RPC, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "bar"
		policy.Rules = `acl = "write"`
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/policies", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		policies, ok := raw.(structs.ACLPolicyListStubs)
		require.True(t, ok)
		// builtin policies + the 2 we just inserted and the 1 inserted when creating the fooACLRead token + 2 namespace-management
		require.Len(t, policies, len(structs.ACLBuiltinPolicies)+5)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/policies", nil)
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		policies, ok := raw.(structs.ACLPolicyListStubs)
		require.True(t, ok)
		require.Len(t, policies, 2)
	})

	t.Run("user-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/policies", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLPolicyList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		policies, ok := raw.(structs.ACLPolicyListStubs)
		require.True(t, ok)
		require.Len(t, policies, 2)
	})
}

func TestACLEndpoint_Enterprise_RoleRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(a.RPC, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foo"
	})
	require.NoError(t, err)

	t.Run("not-found-in-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/role/"+fooRole.ID, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "bar")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleCRUD(resp, req)

		require.Error(t, err)
		require.ErrorContains(t, err, "Requested role not found in namespace")
		require.Nil(t, raw)
		require.Equal(t, 404, resp.Result().StatusCode)

		// setup the request
		req, _ = http.NewRequest("GET", "/v1/acl/role/name/"+fooRole.Name, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "bar")
		resp = httptest.NewRecorder()

		// make the request
		raw, err = a.srv.ACLRoleReadByName(resp, req)

		require.Error(t, err)
		require.ErrorContains(t, err, "Requested role not found in namespace")
		require.Nil(t, raw)
		require.Equal(t, 404, resp.Result().StatusCode)
	})

	t.Run("success", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/role/"+fooRole.ID, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleCRUD(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		role, ok := raw.(*structs.ACLRole)
		require.True(t, ok)
		require.Equal(t, "foo", role.Namespace)

		// setup the request
		req, _ = http.NewRequest("GET", "/v1/acl/role/name/"+fooRole.Name, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp = httptest.NewRecorder()

		// make the request
		raw, err = a.srv.ACLRoleReadByName(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		role, ok = raw.(*structs.ACLRole)
		require.True(t, ok)
		require.Equal(t, "foo", role.Namespace)
	})
}

func TestACLEndpoint_Enterprise_RoleSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	t.Run("no-such-namespace", func(t *testing.T) {
		role := &structs.ACLRole{
			Name: "foo-acl-read",
		}

		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/role", jsonBody(role))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "food")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleCreate(resp, req)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
		require.Nil(t, raw)
	})

	t.Run("success", func(t *testing.T) {
		role := &structs.ACLRole{
			Name: "role1",
		}

		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/role", jsonBody(role))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleCreate(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		role, ok := raw.(*structs.ACLRole)
		require.True(t, ok)
		require.Equal(t, "foo", role.Namespace)
	})

	t.Run("ns-in-body", func(t *testing.T) {
		role := &structs.ACLRole{
			Name:           "role2",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/role", jsonBody(role))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleCreate(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		role, ok := raw.(*structs.ACLRole)
		require.True(t, ok)
		require.Equal(t, "foo", role.Namespace)
	})
}

func TestACLEndpoint_Enterprise_RoleDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooACLWrite, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "write" }`)
	require.NoError(t, err)

	fooRole, err := upsertTestCustomizedRole(a.RPC, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foo"
	})
	require.NoError(t, err)

	// setup the request
	req, _ := http.NewRequest("DELETE", "/v1/acl/role/"+fooRole.ID, nil)
	req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp := httptest.NewRecorder()

	// make the request
	raw, err := a.srv.ACLRoleCRUD(resp, req)

	// validate the response
	require.NoError(t, err)
	require.Equal(t, true, raw)

	// setup the request
	req, _ = http.NewRequest("GET", "/v1/acl/role/"+fooRole.ID, nil)
	req.Header.Add("X-Consul-Token", fooACLWrite.SecretID)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp = httptest.NewRecorder()

	// make the request
	raw, err = a.srv.ACLRoleCRUD(resp, req)

	// validate the response
	require.Error(t, err)
	require.ErrorContains(t, err, "Requested role not found in namespace")
	require.Nil(t, raw)
	require.Equal(t, 404, resp.Result().StatusCode)
}

func TestACLEndpoint_Enterprise_RoleList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "bar", nil)
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(a.RPC, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedRole(a.RPC, TestDefaultInitialManagementToken, "dc1", func(role *structs.ACLRole) {
		role.Namespace = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/roles", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		roles, ok := raw.(structs.ACLRoles)
		require.True(t, ok)
		require.Len(t, roles, 2)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/roles", nil)
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		roles, ok := raw.(structs.ACLRoles)
		require.True(t, ok)
		require.Len(t, roles, 1)
	})

	t.Run("user-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/roles", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLRoleList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		roles, ok := raw.(structs.ACLRoles)
		require.True(t, ok)
		require.Len(t, roles, 1)
	})
}

func TestACLEndpoint_Enterprise_AuthMethodRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	t.Run("not-found-in-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/auth-method/"+fooMethod.Name, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "bar")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodCRUD(resp, req)

		require.Error(t, err)
		require.ErrorContains(t, err, "Requested auth method not found in namespace")
		require.Nil(t, raw)
		require.Equal(t, 404, resp.Result().StatusCode)
	})

	t.Run("success", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/auth-method/"+fooMethod.Name, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodCRUD(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		method, ok := raw.(*structs.ACLAuthMethod)
		require.True(t, ok)
		require.Equal(t, "foo", method.Namespace)
	})
}

func TestACLEndpoint_Enterprise_AuthMethodSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	t.Run("no-such-namespace", func(t *testing.T) {
		method := &structs.ACLAuthMethod{
			Name: "foo",
			Type: "testing",
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/auth-method", jsonBody(method))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "food")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodCreate(resp, req)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
		require.Nil(t, raw)
	})

	t.Run("success", func(t *testing.T) {
		method := &structs.ACLAuthMethod{
			Name: "foo",
			Type: "testing",
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/auth-method", jsonBody(method))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodCreate(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		method, ok := raw.(*structs.ACLAuthMethod)
		require.True(t, ok)
		require.Equal(t, "foo", method.Namespace)
	})

	t.Run("ns-in-body", func(t *testing.T) {
		method := &structs.ACLAuthMethod{
			Name:           "foo2",
			Type:           "testing",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/auth-method", jsonBody(method))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodCreate(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		method, ok := raw.(*structs.ACLAuthMethod)
		require.True(t, ok)
		require.Equal(t, "foo", method.Namespace)
	})

}

func TestACLEndpoint_Enterprise_AuthMethodDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	// setup the request
	req, _ := http.NewRequest("DELETE", "/v1/acl/auth-method/"+fooMethod.Name, nil)
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp := httptest.NewRecorder()

	// make the request
	raw, err := a.srv.ACLAuthMethodCRUD(resp, req)

	// validate the response
	require.NoError(t, err)
	require.Equal(t, true, raw)

	// setup the request
	req, _ = http.NewRequest("GET", "/v1/acl/auth-method/"+fooMethod.Name, nil)
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp = httptest.NewRecorder()

	// make the request
	raw, err = a.srv.ACLAuthMethodCRUD(resp, req)

	// validate the response
	require.Error(t, err)
	require.ErrorContains(t, err, "Requested auth method not found in namespace")
	require.Nil(t, raw)
	require.Equal(t, 404, resp.Result().StatusCode)
}

func TestACLEndpoint_Enterprise_AuthMethodList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "bar", nil)
	require.NoError(t, err)

	_, err = upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)
	_, err = upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/auth-methods", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		methods, ok := raw.(structs.ACLAuthMethodListStubs)
		require.True(t, ok)
		require.Len(t, methods, 2)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/auth-methods", nil)
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		methods, ok := raw.(structs.ACLAuthMethodListStubs)
		require.True(t, ok)
		require.Len(t, methods, 1)
	})

	t.Run("user-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/auth-methods", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLAuthMethodList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		methods, ok := raw.(structs.ACLAuthMethodListStubs)
		require.True(t, ok)
		require.Len(t, methods, 1)
	})
}

func TestACLEndpoint_Enterprise_BindingRuleRead(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	fooRule, err := upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.Namespace = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "foo"
	})
	require.NoError(t, err)

	t.Run("not-found-in-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/binding-rule/"+fooRule.ID, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "bar")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleCRUD(resp, req)

		require.Error(t, err)
		require.ErrorContains(t, err, "Requested binding rule not found in namespace")
		require.Nil(t, raw)
		require.Equal(t, 404, resp.Result().StatusCode)
	})

	t.Run("success", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/binding-rule/"+fooRule.ID, nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleCRUD(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)

		rule, ok := raw.(*structs.ACLBindingRule)
		require.True(t, ok)
		require.Equal(t, "foo", rule.Namespace)
	})
}

func TestACLEndpoint_Enterprise_BindingRuleSet(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	t.Run("no-such-namespace", func(t *testing.T) {
		rule := &structs.ACLBindingRule{
			BindName:   "foo",
			BindType:   structs.BindingRuleBindTypeService,
			AuthMethod: fooMethod.Name,
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/binding-rule", jsonBody(rule))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "food")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleCreate(resp, req)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"food\" does not exist")
		require.Nil(t, raw)
	})

	t.Run("success", func(t *testing.T) {
		rule := &structs.ACLBindingRule{
			BindName:   "foo",
			BindType:   structs.BindingRuleBindTypeService,
			AuthMethod: fooMethod.Name,
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/binding-rule", jsonBody(rule))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleCreate(resp, req)
		require.NoError(t, err)
		require.NotNil(t, raw)

		rule, ok := raw.(*structs.ACLBindingRule)
		require.True(t, ok)
		require.Equal(t, "foo", rule.Namespace)
	})
	t.Run("ns-in-body", func(t *testing.T) {
		rule := &structs.ACLBindingRule{
			BindName:       "foo2",
			BindType:       structs.BindingRuleBindTypeService,
			AuthMethod:     fooMethod.Name,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		// setup the request
		req, _ := http.NewRequest("PUT", "/v1/acl/binding-rule", jsonBody(rule))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleCreate(resp, req)
		require.NoError(t, err)
		require.NotNil(t, raw)

		rule, ok := raw.(*structs.ACLBindingRule)
		require.True(t, ok)
		require.Equal(t, "foo", rule.Namespace)
	})
}

func TestACLEndpoint_Enterprise_BindingRuleDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)

	fooRule, err := upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.Namespace = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "foo"
	})
	require.NoError(t, err)

	// setup the request
	req, _ := http.NewRequest("DELETE", "/v1/acl/binding-rule/"+fooRule.ID, nil)
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp := httptest.NewRecorder()

	// make the request
	raw, err := a.srv.ACLBindingRuleCRUD(resp, req)

	// validate the response
	require.NoError(t, err)
	require.Equal(t, true, raw)

	// setup the request
	req, _ = http.NewRequest("GET", "/v1/acl/binding-rule/"+fooRule.ID, nil)
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp = httptest.NewRecorder()

	// make the request
	raw, err = a.srv.ACLBindingRuleCRUD(resp, req)

	// validate the response
	require.Error(t, err)
	require.ErrorContains(t, err, "Requested binding rule not found in namespace")
	require.Nil(t, raw)
	require.Equal(t, 404, resp.Result().StatusCode)
}

func TestACLEndpoint_Enterprise_BindingRuleList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "bar", nil)
	require.NoError(t, err)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
	})
	require.NoError(t, err)
	barMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "bar"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.Namespace = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "foo"
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = barMethod.Name
		rule.Namespace = "bar"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "bar"
	})
	require.NoError(t, err)

	fooACLRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { acl = "read" }`)
	require.NoError(t, err)

	t.Run("wildcard", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/binding-rules", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		rules, ok := raw.(structs.ACLBindingRules)
		require.True(t, ok)
		require.Len(t, rules, 2)
	})

	t.Run("acl-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/binding-rules", nil)
		req.Header.Add("X-Consul-Token", fooACLRead.SecretID)
		req.Header.Add("X-Consul-Namespace", "*")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		rules, ok := raw.(structs.ACLBindingRules)
		require.True(t, ok)
		require.Len(t, rules, 1)
	})

	t.Run("user-filtered", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/binding-rules", nil)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLBindingRuleList(resp, req)

		require.NoError(t, err)
		require.NotNil(t, raw)
		rules, ok := raw.(structs.ACLBindingRules)
		require.True(t, ok)
		require.Len(t, rules, 1)
	})
}

func TestACLEndpoint_Enterprise_LoginLogout(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	testauth.InstallSessionToken(testSessionID, "token1", "foo", "demo1", "abc123")

	loginInput := &structs.ACLLoginParams{
		AuthMethod:  fooMethod.Name,
		BearerToken: "token1",
		Meta:        map[string]string{"foo": "bar"},
	}

	req, _ := http.NewRequest("POST", "/v1/acl/login", jsonBody(loginInput))
	req.Header.Add("X-Consul-Namespace", "foo")
	resp := httptest.NewRecorder()
	obj, err := a.srv.ACLLogin(resp, req)
	require.NoError(t, err)

	token, ok := obj.(*structs.ACLToken)
	require.True(t, ok)

	// 36 = length of the string form of uuids
	require.Len(t, token.AccessorID, 36)
	require.Len(t, token.SecretID, 36)
	require.Equal(t, `token created via login: {"foo":"bar"}`, token.Description)
	require.True(t, token.Local)
	require.Len(t, token.Policies, 0)
	require.Len(t, token.Roles, 0)
	require.Len(t, token.ServiceIdentities, 1)
	require.Equal(t, "web", token.ServiceIdentities[0].ServiceName)
	require.Len(t, token.ServiceIdentities[0].Datacenters, 0)
	require.True(t, token.CreateIndex > 0)
	require.Equal(t, token.CreateIndex, token.ModifyIndex)
	require.NotNil(t, token.Hash)
	require.NotEqual(t, token.Hash, []byte{})
	require.Equal(t, "foo", token.Namespace)

	req, _ = http.NewRequest("GET", "/v1/acl/logout", nil)
	req.Header.Add("X-Consul-Token", token.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.ACLLogout(resp, req)
	require.NoError(t, err)

	// verify the token was deleted
	req, _ = http.NewRequest("GET", "/v1/acl/token/"+token.AccessorID, nil)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	resp = httptest.NewRecorder()

	// make the request
	_, err = a.srv.ACLTokenCRUD(resp, req)
	require.Error(t, err)
	require.ErrorContains(t, err, "token not found in namespace")
}

func TestACLEndpoint_Enterprise_ListByAuthMethod(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "bar", nil)
	require.NoError(t, err)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Name = "test"
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	defaultMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Name = "test"
		method.Namespace = "default"
		method.Config = map[string]interface{}{
			"SessionID":    testSessionID,
			"MapNamespace": true,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = defaultMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Namespace = "default"
	})
	require.NoError(t, err)

	testauth.InstallSessionToken(testSessionID, "token1", "bar", "demo1", "abc123")
	testauth.InstallSessionToken(testSessionID, "token2", "foo", "demo2", "abc123")
	testauth.InstallSessionToken(testSessionID, "token3", "default", "demo3", "abc123")

	login := func(t *testing.T, ns, bearer string) *structs.ACLToken {
		loginInput := &structs.ACLLoginParams{
			AuthMethod:  "test",
			BearerToken: bearer,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/login", jsonBody(loginInput))
		req.Header.Add("X-Consul-Namespace", ns)
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLLogin(resp, req)
		require.NoError(t, err)

		token, ok := obj.(*structs.ACLToken)
		require.True(t, ok)
		require.NotNil(t, token)
		return token
	}

	// login to create some tokens
	// 3 associated with the auth method from the default namespace
	// 1 associated with the auth method in the foo namespace
	_ = login(t, "default", "token1")
	_ = login(t, "default", "token2")
	_ = login(t, "default", "token3")
	_ = login(t, "foo", "token2")

	t.Run("wildcard-token-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens?authmethod-ns=default&authmethod=test", nil)
		req.Header.Add("X-Consul-Namespace", "*")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		require.NoError(t, err)
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		require.Len(t, tokens, 3)
	})

	t.Run("wildcard-token-namespace-foo-method-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens?authmethod-ns=foo&authmethod=test", nil)
		req.Header.Add("X-Consul-Namespace", "*")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		require.NoError(t, err)
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		require.Len(t, tokens, 1)
	})

	t.Run("wildcard-token-namespace-no-method-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens?&authmethod=test", nil)
		req.Header.Add("X-Consul-Namespace", "*")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		require.NoError(t, err)
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		require.Len(t, tokens, 3)
	})

	t.Run("foo-token-namespace", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens?authmethod-ns=default&authmethod=test", nil)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		require.NoError(t, err)
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		require.Len(t, tokens, 1)
	})

	t.Run("wildcard-authmethod-ns", func(t *testing.T) {
		// setup the request
		req, _ := http.NewRequest("GET", "/v1/acl/tokens?authmethod-ns=*&authmethod="+defaultMethod.Name, nil)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		_, err := a.srv.ACLTokenList(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot list tokens by auth method with the wildcard namespace specifier")
	})

}

func TestACLEndpoint_Enterprise_ListByAuthMethod_partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	// SETUP: Two partitions: each with one non-default namespace with a similar name.

	testrpc.WaitForLeader(t, a.RPC, "dc1")
	_, err := upsertTestPartition(a.rpcClientPartitions, TestDefaultInitialManagementToken, "team-foo", nil)
	require.NoError(t, err)
	_, err = upsertTestPartition(a.rpcClientPartitions, TestDefaultInitialManagementToken, "team-bar", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespaceInPartition(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", "team-foo", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespaceInPartition(a.RPC, TestDefaultInitialManagementToken, "dc1", "bar", "team-bar", nil)
	require.NoError(t, err)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)
	{ // SETUP: one auth method in team-foo/foo
		fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
			method.Name = "test"
			method.Namespace = "foo"
			method.Config = map[string]interface{}{
				"SessionID": testSessionID,
			}
			method.Partition = "team-foo"
		})
		require.NoError(t, err)
		_, err2 := upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
			rule.AuthMethod = fooMethod.Name
			rule.BindType = structs.BindingRuleBindTypeService
			rule.BindName = "web"
			rule.Namespace = "foo"
			rule.Partition = "team-foo"
		})
		require.NoError(t, err2)
	}
	{ // SETUP: one auth method in default/default
		defaultMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
			method.Name = "test2"
			method.Config = map[string]interface{}{
				"SessionID": testSessionID,
			}
		})
		require.NoError(t, err)

		_, err2 := upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
			rule.AuthMethod = defaultMethod.Name
			rule.BindType = structs.BindingRuleBindTypeService
			rule.BindName = "web"
		})
		require.NoError(t, err2)
	}
	{ // SETUP: one auth method in team-bar/default with namespace mapping enabled
		barMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
			method.Name = "test"
			method.Namespace = "default"
			method.Config = map[string]interface{}{
				"SessionID":    testSessionID,
				"MapNamespace": true,
			}
			method.Partition = "team-bar"
		})
		require.NoError(t, err)

		_, err2 := upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
			rule.AuthMethod = barMethod.Name
			rule.BindType = structs.BindingRuleBindTypeService
			rule.BindName = "web"
			rule.Partition = "team-bar"
		})
		require.NoError(t, err2)
	}

	testauth.InstallSessionToken(testSessionID, "token1", "bar", "demo1", "abc123")
	testauth.InstallSessionToken(testSessionID, "token2", "foo", "demo2", "abc123")
	testauth.InstallSessionToken(testSessionID, "token3", "default", "demo3", "abc123")
	testauth.InstallSessionToken(testSessionID, "token4", "bar", "demo4", "abc123")

	login := func(t *testing.T, ns, ap, bearer, authmethod, expectNamespace string) {
		if expectNamespace == "" {
			expectNamespace = ns
		}

		loginInput := &structs.ACLLoginParams{
			AuthMethod:  authmethod,
			BearerToken: bearer,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/login", jsonBody(loginInput))
		req.Header.Add("X-Consul-Namespace", ns)
		req.Header.Add("X-Consul-Partition", ap)
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLLogin(resp, req)
		require.NoError(t, err)

		token, ok := obj.(*structs.ACLToken)
		require.True(t, ok)
		require.NotNil(t, token)

		require.Equal(t, acl.PartitionOrDefault(ap), token.Partition)
		require.Equal(t, acl.NamespaceOrDefault(expectNamespace), token.Namespace)
	}

	request := func(t *testing.T, reqAP, reqNS, amNS, amName string) (structs.ACLTokenListStubs, error) {
		url := "/v1/acl/tokens?"
		if amNS != "" {
			url += "authmethod-ns=" + amNS + "&"
		}
		url += "authmethod=" + amName

		// setup the request
		req, _ := http.NewRequest("GET", url, nil)
		if reqAP != "" {
			req.Header.Add("X-Consul-Partition", reqAP)
		}
		if reqNS != "" {
			req.Header.Add("X-Consul-Namespace", reqNS)
		}
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()

		// make the request
		raw, err := a.srv.ACLTokenList(resp, req)
		if err != nil {
			return nil, err
		}
		tokens, ok := raw.(structs.ACLTokenListStubs)
		require.True(t, ok)
		return tokens, nil
	}

	// login to create some tokens
	//
	// 2 associated with the auth method in the default namespace
	// 2 associated with the auth method in the foo namespace
	// 2 associated with the auth method in the bar namespace
	login(t, "foo", "team-foo", "token1", "test", "foo")
	login(t, "foo", "team-foo", "token2", "test", "foo")
	login(t, "default", "team-bar", "token4", "test", "bar")
	login(t, "default", "team-bar", "token3", "test", "default")
	login(t, "default", "", "token3", "test2", "default")
	login(t, "default", "default", "token2", "test2", "default")

	// SETUP: one auth method in team-foo/foo
	// SETUP: one auth method in default/default
	// SETUP: one auth method in team-bar/default with namespace mapping enabled

	assertTokenPartitions := func(t *testing.T, tokens structs.ACLTokenListStubs, expect []string) {
		require.Len(t, tokens, len(expect))

		var got []string
		for _, tok := range tokens {
			got = append(got, tok.Partition+"/"+tok.Namespace)
		}
		sort.Strings(got)

		require.ElementsMatch(t, expect, got)
	}

	t.Run("default method has two tokens in the partition", func(t *testing.T) {
		tokens, err := request(t, "default", "*", "default", "test2")
		require.NoError(t, err)
		assertTokenPartitions(t, tokens, []string{"default/default", "default/default"})
	})
	t.Run("bar method has two tokens in the partition", func(t *testing.T) {
		tokens, err := request(t, "team-bar", "*", "default", "test")
		require.NoError(t, err)
		assertTokenPartitions(t, tokens, []string{"team-bar/bar", "team-bar/default"})
	})
	t.Run("foo method has two tokens in the partition", func(t *testing.T) {
		tokens, err := request(t, "team-foo", "*", "foo", "test")
		require.NoError(t, err)
		assertTokenPartitions(t, tokens, []string{"team-foo/foo", "team-foo/foo"})
	})

	t.Run("wildcard-token-namespace-partition-team-foo", func(t *testing.T) {
		tokens, err := request(t, "team-foo", "*", "foo", "test")
		require.NoError(t, err)
		require.Len(t, tokens, 2)
		for _, token := range tokens {
			require.Equal(t, token.EnterpriseMeta.Partition, "team-foo")
		}
	})

	t.Run("wildcard-token-partition-not-allowed", func(t *testing.T) {
		_, err := request(t, "*", "*", "foo", "test")
		require.Error(t, err, "Cannot use a wildcard partition with this endpoint")
	})

	t.Run("no-partition-no-namespace-provided", func(t *testing.T) {
		tokens, err := request(t, "", "", "", "test2")
		require.NoError(t, err)
		require.Len(t, tokens, 2)
		for _, token := range tokens {
			require.Equal(t, token.EnterpriseMeta.Partition, "default")
			require.Equal(t, token.EnterpriseMeta.Namespace, "default")
		}
	})

	t.Run("partition-with-no-namespace", func(t *testing.T) {
		tokens, err := request(t, "team-bar", "", "", "test")
		require.NoError(t, err)
		require.Len(t, tokens, 1)
		for _, token := range tokens {
			require.Equal(t, token.EnterpriseMeta.Partition, "team-bar")
			require.Equal(t, token.EnterpriseMeta.Namespace, "default")
		}
	})

	t.Run("wildcard-authmethod-ns", func(t *testing.T) {
		_, err := request(t, "team-foo", "foo", "*", "test2")
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot list tokens by auth method with the wildcard namespace specifier")
	})

}

func TestACLEndpoint_Enterprise_LoginLogout_AlternateNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)

	fooMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
			// even though we have requested Namespace mapping, this should still give us a token in the foo namespace
			"MapNamespace": true,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = fooMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Namespace = "foo"
	})
	require.NoError(t, err)

	defaultMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "default"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
			// even though we have requested Namespace mapping, this should still give us a token in the foo namespace
			"MapNamespace": true,
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = defaultMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Namespace = "default"
	})
	require.NoError(t, err)

	testauth.InstallSessionToken(testSessionID, "token1", "default", "demo1", "abc123")
	testauth.InstallSessionToken(testSessionID, "token2", "foo", "demo2", "abc123")

	loginInput := &structs.ACLLoginParams{
		AuthMethod:  fooMethod.Name,
		BearerToken: "token1",
		Meta:        map[string]string{"foo": "bar"},
	}

	req, _ := http.NewRequest("POST", "/v1/acl/login", jsonBody(loginInput))
	req.Header.Add("X-Consul-Namespace", "foo")
	resp := httptest.NewRecorder()
	obj, err := a.srv.ACLLogin(resp, req)
	require.NoError(t, err)

	token, ok := obj.(*structs.ACLToken)
	require.True(t, ok)
	require.NotNil(t, token)
	// ensure that the namespace wasn't allowed to be "default"
	require.Equal(t, "foo", token.Namespace)

	req, _ = http.NewRequest("GET", "/v1/acl/logout", nil)
	req.Header.Add("X-Consul-Token", token.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.ACLLogout(resp, req)
	require.NoError(t, err)

	// verify the token was deleted
	req, _ = http.NewRequest("GET", "/v1/acl/token/"+token.AccessorID, nil)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	resp = httptest.NewRecorder()

	// make the request
	_, err = a.srv.ACLTokenCRUD(resp, req)
	require.Error(t, err)
	require.ErrorContains(t, err, "token not found in namespace")

	// login using the auth method in the default for a token in the foo ns
	loginInput = &structs.ACLLoginParams{
		AuthMethod:  defaultMethod.Name,
		BearerToken: "token2",
	}

	req, _ = http.NewRequest("POST", "/v1/acl/login", jsonBody(loginInput))
	resp = httptest.NewRecorder()
	obj, err = a.srv.ACLLogin(resp, req)
	require.NoError(t, err)

	token, ok = obj.(*structs.ACLToken)
	require.True(t, ok)
	require.NotNil(t, token)
	// ensure that the token was created in the "foo" namespace instead of default
	require.Equal(t, "foo", token.Namespace)

	req, _ = http.NewRequest("GET", "/v1/acl/logout", nil)
	req.Header.Add("X-Consul-Token", token.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.ACLLogout(resp, req)
	require.NoError(t, err)

	// verify the token was deleted
	req, _ = http.NewRequest("GET", "/v1/acl/token/"+token.AccessorID, nil)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	resp = httptest.NewRecorder()

	// make the request
	_, err = a.srv.ACLTokenCRUD(resp, req)
	require.Error(t, err)
	require.ErrorContains(t, err, "token not found in namespace")
}

func TestACLEndpoint_Enterprise_LoginLogout_AlternateNamespace_OneDotEight(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	testSessionID := testauth.StartSession()
	defer testauth.ResetSession(testSessionID)

	_, err = upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
		// should still not map the namespace though since the auth method is not in the default namespace.
		method.NamespaceRules = []*structs.ACLAuthMethodNamespaceRule{
			{Selector: "", BindNamespace: "${serviceaccount.namespace}"},
		}
	})
	testutil.RequireErrorContains(t, err, "Invalid Auth Method: NamespaceRules are only allowed in default namespace")

	defaultMethod, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "default"
		method.Config = map[string]interface{}{
			"SessionID": testSessionID,
		}
		// even though we have requested Namespace mapping, this should still give us a token in the foo namespace
		method.NamespaceRules = []*structs.ACLAuthMethodNamespaceRule{
			{Selector: "", BindNamespace: "${serviceaccount.namespace}"},
		}
	})
	require.NoError(t, err)

	_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = defaultMethod.Name
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "web"
		rule.Namespace = "default"
	})
	require.NoError(t, err)

	testauth.InstallSessionToken(testSessionID, "token1", "default", "demo1", "abc123")
	testauth.InstallSessionToken(testSessionID, "token2", "foo", "demo2", "abc123")

	// login using the auth method in the default for a token in the foo ns
	loginInput := &structs.ACLLoginParams{
		AuthMethod:  defaultMethod.Name,
		BearerToken: "token2",
	}

	req, _ := http.NewRequest("POST", "/v1/acl/login", jsonBody(loginInput))
	resp := httptest.NewRecorder()
	obj, err := a.srv.ACLLogin(resp, req)
	require.NoError(t, err)

	token, ok := obj.(*structs.ACLToken)
	require.True(t, ok)
	require.NotNil(t, token)
	// ensure that the token was created in the "foo" namespace instead of default
	require.Equal(t, "foo", token.Namespace)

	req, _ = http.NewRequest("GET", "/v1/acl/logout", nil)
	req.Header.Add("X-Consul-Token", token.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.ACLLogout(resp, req)
	require.NoError(t, err)

	// verify the token was deleted
	req, _ = http.NewRequest("GET", "/v1/acl/token/"+token.AccessorID, nil)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	resp = httptest.NewRecorder()

	// make the request
	_, err = a.srv.ACLTokenCRUD(resp, req)
	require.Error(t, err)
	require.ErrorContains(t, err, "token not found in namespace")
}

func TestACL_Enterprise_Authorize(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	policyReq := structs.ACLPolicySetRequest{
		Policy: structs.ACLPolicy{
			Name:  "test",
			Rules: `namespace "foo" { service_prefix "" { policy = "read" } } namespace "bar" { key_prefix "" { policy = "write" }}`,
		},
		Datacenter:   "dc1",
		WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
	}
	var policy structs.ACLPolicy
	require.NoError(t, a.RPC(context.Background(), "ACL.PolicySet", &policyReq, &policy))

	tokenReq := structs.ACLTokenSetRequest{
		ACLToken: structs.ACLToken{
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: policy.ID,
				},
			},
		},
		Datacenter:   "dc1",
		WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
	}

	var token structs.ACLToken
	require.NoError(t, a.RPC(context.Background(), "ACL.TokenSet", &tokenReq, &token))

	t.Run("initial-management-token", func(t *testing.T) {
		request := []structs.ACLAuthorizationRequest{
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "read",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "read",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "write",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "write",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			{
				Resource: "namespace",
				Segment:  "foo",
				Access:   "write",
			},
			{
				Resource: "namespace",
				Segment:  "bar",
				Access:   "write",
			},
			{
				Resource: "namespace",
				Segment:  "foo",
				Access:   "read",
			},
			{
				Resource: "namespace",
				Segment:  "bar",
				Access:   "read",
			},
		}

		req, _ := http.NewRequest("POST", "/v1/internal/acl/authorize", jsonBody(request))
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		recorder := httptest.NewRecorder()
		raw, err := a.srv.ACLAuthorize(recorder, req)
		require.NoError(t, err)
		responses, ok := raw.([]structs.ACLAuthorizationResponse)
		require.True(t, ok)
		require.Len(t, responses, len(request))

		for idx, req := range request {
			resp := responses[idx]

			require.Equal(t, req, resp.ACLAuthorizationRequest)
			require.True(t, resp.Allow, "should have allowed all access for initial management token")
		}
	})

	t.Run("custom-token", func(t *testing.T) {
		request := []structs.ACLAuthorizationRequest{
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "read",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "read",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "write",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			{
				Resource:       "key",
				Segment:        "foo",
				Access:         "write",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			{
				Resource: "namespace",
				Segment:  "foo",
				Access:   "write",
			},
			{
				Resource: "namespace",
				Segment:  "bar",
				Access:   "write",
			},
			{
				Resource: "namespace",
				Segment:  "foo",
				Access:   "read",
			},
			{
				Resource: "namespace",
				Segment:  "bar",
				Access:   "read",
			},
			{
				Resource: "namespace",
				Segment:  "baz",
				Access:   "read",
			},
		}

		expected := []bool{
			false, // key:read:foo
			true,  // key:read:bar
			false, // key:write:foo
			true,  // key:write:bar
			false, // namespace:write
			false, // namespace:write
			true,  // namespace:read
			true,  // namespace:read
			false, // namespace:read other ns
		}

		req, _ := http.NewRequest("POST", "/v1/internal/acl/authorize", jsonBody(request))
		req.Header.Add("X-Consul-Token", token.SecretID)
		recorder := httptest.NewRecorder()
		raw, err := a.srv.ACLAuthorize(recorder, req)
		require.NoError(t, err)
		responses, ok := raw.([]structs.ACLAuthorizationResponse)
		require.True(t, ok)
		require.Len(t, responses, len(request))
		require.Len(t, responses, len(expected))

		for idx, req := range request {
			resp := responses[idx]

			require.Equal(t, req, resp.ACLAuthorizationRequest)
			require.Equal(t, expected[idx], resp.Allow, "request %d - %+v returned unexpected response", idx, resp.ACLAuthorizationRequest)
		}
	})
}
