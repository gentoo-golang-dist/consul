//go:build consulent && !consulpro
// +build consulent,!consulpro

// These tests do not run with consulpro tag because the builtin license for that build does not include namespaces.

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbacl"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/testrpc"
)

// NOTE: The tests contained herein are designed to test the HTTP API
//       They are not intended to thoroughly test the backing RPC
//       functionality as that will be done with other tests.

func testNamespaceHTTPInjectACLs(t *testing.T, dc string, token string, rpcFn func(context.Context, string, interface{}, interface{}) error) map[string]string {
	nameMap := make(map[string]string)

	policies := structs.ACLPolicies{
		&structs.ACLPolicy{
			Name:  "operator-read",
			Rules: `operator = "read"`,
		},
		&structs.ACLPolicy{
			Name:  "operator-write",
			Rules: `operator = "write"`,
		},
		&structs.ACLPolicy{
			Name:  "acl-read",
			Rules: `acl = "read"`,
		},
		&structs.ACLPolicy{
			Name:  "acl-write",
			Rules: `acl = "write"`,
		},
	}

	roles := structs.ACLRoles{
		&structs.ACLRole{
			Name: "role-read",
			Policies: []structs.ACLRolePolicyLink{
				{
					Name: "operator-read",
				},
				{
					Name: "acl-read",
				},
			},
		},
		&structs.ACLRole{
			Name: "role-write",
			Policies: []structs.ACLRolePolicyLink{
				{
					Name: "operator-write",
				},
				{
					Name: "acl-write",
				},
			},
		},
	}

	for _, policy := range policies {
		req := structs.ACLPolicySetRequest{
			Policy:       *policy,
			Datacenter:   dc,
			WriteRequest: structs.WriteRequest{Token: token},
		}
		var reply structs.ACLPolicy
		require.NoError(t, rpcFn(context.Background(), "ACL.PolicySet", &req, &reply))
		nameMap[reply.Name] = reply.ID
	}

	for _, role := range roles {
		req := structs.ACLRoleSetRequest{
			Role:         *role,
			Datacenter:   dc,
			WriteRequest: structs.WriteRequest{Token: token},
		}

		var reply structs.ACLRole
		require.NoError(t, rpcFn(context.Background(), "ACL.RoleSet", &req, &reply))
		nameMap[reply.Name] = reply.ID
	}

	return nameMap
}

func TestHTTP_Namespace_Create(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// inject some test policies
	nameMap := testNamespaceHTTPInjectACLs(t, a.Config.Datacenter, TestDefaultInitialManagementToken, a.RPC)

	t.Run("No Body", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "The Namespace definition must be provided in the body")
		require.Nil(t, ns)
	})

	t.Run("Body Invalid", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace", bytes.NewReader([]byte("abc")))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace decoding failed:")
		require.Nil(t, ns)
	})

	t.Run("No Name", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace",
			bytes.NewReader([]byte(`{"Description": "no name"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace name is required")
		require.Nil(t, ns)
	})

	t.Run("RPC Error", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace",
			bytes.NewReader([]byte(`{"Name": "no spaces allowed"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCreate(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "is not a valid DNS hostname")
		require.Nil(t, ns)
	})

	t.Run("Create", func(t *testing.T) {
		ns := &pbnamespace.Namespace{
			Name: "foo",
			Meta: map[string]string{
				"foo": "bar",
			},
			Description: "newly created namespace",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["operator-read"],
					},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["role-read"],
					},
				},
			},
		}

		bodyBytes, err := json.Marshal(ns)
		require.NoError(t, err)

		req, err := http.NewRequest("PUT", "/v1/namespace", bytes.NewReader(bodyBytes))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		nsRaw, err := a.srv.NamespaceCreate(resp, req)
		require.NoError(t, err)
		require.NotNil(t, nsRaw)
		apiNs, ok := nsRaw.(*api.Namespace)
		require.True(t, ok)
		require.NotNil(t, apiNs)
		require.Len(t, apiNs.Meta, 1)
		require.Contains(t, apiNs.Meta, "foo")
		require.Equal(t, apiNs.Meta["foo"], "bar")
		require.Equal(t, "foo", apiNs.Name)
		require.Equal(t, "newly created namespace", apiNs.Description)
		require.NotNil(t, apiNs.ACLs)
		require.Len(t, apiNs.ACLs.PolicyDefaults, 1)
		require.Len(t, apiNs.ACLs.RoleDefaults, 1)
		require.Equal(t, nameMap["operator-read"], apiNs.ACLs.PolicyDefaults[0].ID)
		require.Equal(t, "operator-read", apiNs.ACLs.PolicyDefaults[0].Name)
		require.Equal(t, nameMap["role-read"], apiNs.ACLs.RoleDefaults[0].ID)
		require.Equal(t, "role-read", apiNs.ACLs.RoleDefaults[0].Name)
		require.NotEqual(t, uint64(0), apiNs.CreateIndex)
		require.NotEqual(t, uint64(0), apiNs.ModifyIndex)
	})
}

func TestHTTP_Namespace_Update(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// inject some test policies
	nameMap := testNamespaceHTTPInjectACLs(t, a.Config.Datacenter, TestDefaultInitialManagementToken, a.RPC)

	t.Run("No Name in URL", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace/", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Missing namespace name")
		require.Nil(t, ns)
	})

	t.Run("No Body", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace/foo", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "The Namespace definition must be provided in the body")
		require.Nil(t, ns)
	})

	t.Run("Body Invalid", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace/foo", bytes.NewReader([]byte("abc")))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace decoding failed:")
		require.Nil(t, ns)
	})

	t.Run("Name Mismatch", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace/foo",
			bytes.NewReader([]byte(`{"Name": "bar", "Description": "no name"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), `Namespace name in the payload ( "bar" ) and URL ( "foo" ) do not match.`)
		require.Nil(t, ns)
	})

	t.Run("RPC Error", func(t *testing.T) {
		req, err := http.NewRequest("PUT", "/v1/namespace/_foo_",
			bytes.NewReader([]byte(`{"Name": "_foo_"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "not a valid DNS hostname")
		require.Nil(t, ns)
	})

	t.Run("Update", func(t *testing.T) {
		ns := &pbnamespace.Namespace{
			Description: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["operator-read"],
					},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["role-read"],
					},
				},
			},
		}

		bodyBytes, err := json.Marshal(ns)
		require.NoError(t, err)

		req, err := http.NewRequest("PUT", "/v1/namespace/foo", bytes.NewReader(bodyBytes))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		nsRaw, err := a.srv.NamespaceCRUD(resp, req)
		require.NoError(t, err)
		require.NotNil(t, nsRaw)
		apiNS, ok := nsRaw.(*api.Namespace)
		require.True(t, ok)
		require.NotNil(t, apiNS)
		require.Equal(t, "foo", apiNS.Name)
		require.Equal(t, "foo", apiNS.Description)
		require.NotNil(t, apiNS.ACLs)
		require.Len(t, apiNS.ACLs.PolicyDefaults, 1)
		require.Len(t, apiNS.ACLs.RoleDefaults, 1)
		require.Equal(t, nameMap["operator-read"], apiNS.ACLs.PolicyDefaults[0].ID)
		require.Equal(t, "operator-read", apiNS.ACLs.PolicyDefaults[0].Name)
		require.Equal(t, nameMap["role-read"], apiNS.ACLs.RoleDefaults[0].ID)
		require.Equal(t, "role-read", apiNS.ACLs.RoleDefaults[0].Name)
		require.NotEqual(t, uint64(0), apiNS.CreateIndex)
		require.NotEqual(t, uint64(0), apiNS.ModifyIndex)
	})
}

func TestHTTP_Namespace_Read(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// inject some test policies
	nameMap := testNamespaceHTTPInjectACLs(t, a.Config.Datacenter, TestDefaultInitialManagementToken, a.RPC)

	req := pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["operator-read"],
					},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["role-read"],
					},
				},
			},
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
		WriteRequest:     &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
	}
	var ns pbnamespace.Namespace
	require.NoError(t, a.RPC(context.Background(), "Namespace.Write", &req, &ns))

	t.Run("Not Found", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/namespace/not-found", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		_, ok := err.(HTTPError)
		require.True(t, ok)
		require.Contains(t, err.Error(), "Namespace not found")
		require.Nil(t, ns)
	})

	t.Run("No Name in URL", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/namespace/", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Missing namespace name")
		require.Nil(t, ns)
	})

	t.Run("Read", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/namespace/foo", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		nsRaw, err := a.srv.NamespaceCRUD(resp, req)
		require.NoError(t, err)
		require.NotNil(t, nsRaw)
		idx, err := strconv.Atoi(resp.Header().Get("X-Consul-Index"))
		require.NoError(t, err)
		require.Less(t, 1, idx)
		ns, ok := nsRaw.(*api.Namespace)
		require.True(t, ok)
		require.Equal(t, "foo", ns.Name)
		require.NotNil(t, ns.ACLs)
		require.Len(t, ns.ACLs.PolicyDefaults, 1)
		require.Len(t, ns.ACLs.RoleDefaults, 1)
		require.Equal(t, nameMap["operator-read"], ns.ACLs.PolicyDefaults[0].ID)
		require.Equal(t, "operator-read", ns.ACLs.PolicyDefaults[0].Name)
		require.Equal(t, nameMap["role-read"], ns.ACLs.RoleDefaults[0].ID)
		require.Equal(t, "role-read", ns.ACLs.RoleDefaults[0].Name)
		require.NotEqual(t, uint64(0), ns.CreateIndex)
		require.NotEqual(t, uint64(0), ns.ModifyIndex)
	})
}

func TestHTTP_Namespace_List(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// inject some test policies
	nameMap := testNamespaceHTTPInjectACLs(t, a.Config.Datacenter, TestDefaultInitialManagementToken, a.RPC)

	writeReq := pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["operator-read"],
					},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["role-read"],
					},
				},
			},
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
		WriteRequest:     &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
	}
	var ns pbnamespace.Namespace
	require.NoError(t, a.RPC(context.Background(), "Namespace.Write", &writeReq, &ns))

	writeReq = pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name: "bar",
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
		WriteRequest:     &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
	}

	require.NoError(t, a.RPC(context.Background(), "Namespace.Write", &writeReq, &ns))

	req, err := http.NewRequest("GET", "/v1/namespaces", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	resp := httptest.NewRecorder()
	raw, err := a.srv.NamespaceList(resp, req)
	require.NoError(t, err)
	require.NotNil(t, raw)

	idx, err := strconv.Atoi(resp.Header().Get("X-Consul-Index"))
	require.NoError(t, err)
	require.Less(t, 1, idx)

	namespaces, ok := raw.([]*api.Namespace)
	require.True(t, ok)
	require.Len(t, namespaces, 3)

	nsTracker := map[string]bool{
		"foo":     false,
		"bar":     false,
		"default": false,
	}

	for _, ns := range namespaces {
		alreadyFound, ok := nsTracker[ns.Name]
		require.True(t, ok, "Namespace %q not expected in listing", ns.Name)
		require.False(t, alreadyFound, "Namespace %q is duplicated in listing", ns.Name)
		nsTracker[ns.Name] = true
	}

	for nsName, found := range nsTracker {
		require.True(t, found, "Namespace %q not in listing", nsName)
	}
}

func TestHTTP_Namespace_Delete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// inject some test policies
	nameMap := testNamespaceHTTPInjectACLs(t, a.Config.Datacenter, TestDefaultInitialManagementToken, a.RPC)

	req := pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["operator-read"],
					},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID: nameMap["role-read"],
					},
				},
			},
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
		WriteRequest:     &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
	}
	var ns pbnamespace.Namespace
	require.NoError(t, a.RPC(context.Background(), "Namespace.Write", &req, &ns))

	t.Run("No Name in URL", func(t *testing.T) {
		req, err := http.NewRequest("DELETE", "/v1/namespace/", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		ns, err := a.srv.NamespaceCRUD(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Missing namespace name")
		require.Nil(t, ns)
	})

	t.Run("Delete", func(t *testing.T) {
		req, err := http.NewRequest("DELETE", "/v1/namespace/foo", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		obj, err := a.srv.NamespaceCRUD(resp, req)
		require.NoError(t, err)
		require.Nil(t, obj)
	})
}
