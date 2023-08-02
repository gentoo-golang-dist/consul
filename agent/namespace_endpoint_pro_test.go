//go:build consulent && consulpro
// +build consulent,consulpro

package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestHTTP_Namespace_Write(t *testing.T) {
	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	ns := &pbnamespace.Namespace{
		Name:        "foo",
		Description: "newly created namespace",
	}

	bodyBytes, err := json.Marshal(ns)
	require.NoError(t, err)

	req, err := http.NewRequest("PUT", "/v1/namespace", bytes.NewReader(bodyBytes))
	require.NoError(t, err)
	resp := httptest.NewRecorder()
	raw, err := a.srv.NamespaceCreate(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Feature \"Namespaces\" is unlicensed")
}

func TestHTTP_Namespace_Read(t *testing.T) {
	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	req, err := http.NewRequest("GET", "/v1/namespace/default", nil)
	require.NoError(t, err)
	resp := httptest.NewRecorder()
	raw, err := a.srv.NamespaceCRUD(resp, req)
	require.NotNil(t, raw)
	require.NoError(t, err)
	ns, ok := raw.(*pbnamespace.Namespace)
	require.True(t, ok)
	require.Equal(t, "default", ns.Name)
}

func TestHTTP_Namespace_Delete(t *testing.T) {
	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	req, err := http.NewRequest("DELETE", "/v1/namespace/default", nil)
	require.NoError(t, err)
	resp := httptest.NewRecorder()
	raw, err := a.srv.NamespaceCRUD(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Feature \"Namespaces\" is unlicensed")
}

func TestHTTP_Namespace_List(t *testing.T) {
	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	req, err := http.NewRequest("GET", "/v1/namespaces", nil)
	require.NoError(t, err)
	resp := httptest.NewRecorder()
	raw, err := a.srv.NamespaceList(resp, req)
	require.NoError(t, err)
	require.NotNil(t, raw)
	ns, ok := raw.([]*pbnamespace.Namespace)
	require.True(t, ok)
	require.Len(t, ns, 1)
}
