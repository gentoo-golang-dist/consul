// +build consulent

package agent

import (
	"bytes"
	"github.com/hashicorp/consul/agent/structs"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

// The only enterprise specific logic being tested in the Config endpoint
// is that the namespace argument is passed through correctly.
func TestConfig_Get_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// Create a namespace.
	_, err := upsertTestNamespace(a.RPC, "", "dc1", "ns1", nil)
	require.NoError(t, err)

	// Create some config entries.
	reqs := []structs.ConfigEntryRequest{
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name: "foo",
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "bar",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "baz",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	}
	for _, req := range reqs {
		out := false
		require.NoError(t, a.RPC("ConfigEntry.Apply", &req, &out))
	}

	t.Run("invalid-namespace", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/config/service-defaults/bar?ns=*", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()

		_, err = a.srv.configGet(resp, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot use a wildcard namespace with this endpoint")
	})

	t.Run("get a single service entry from a namespace", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults/bar?ns=ns1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.(structs.ConfigEntry)
		require.Equal(t, structs.ServiceDefaults, value.GetKind())
		entry := value.(*structs.ServiceConfigEntry)
		require.Equal(t, entry.Name, "bar")
	})

	t.Run("list both service entries from a namespace", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults?ns=ns1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.([]structs.ConfigEntry)
		require.Len(t, value, 2)
		require.Equal(t, value[0].(*structs.ServiceConfigEntry).Name, "bar")
		require.Equal(t, value[1].(*structs.ServiceConfigEntry).Name, "baz")
	})

	t.Run("list entries in default namespace", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.([]structs.ConfigEntry)
		require.Len(t, value, 1)
		require.Equal(t, value[0].(*structs.ServiceConfigEntry).Name, "foo")
	})
}

func TestConfig_Delete_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	require := require.New(t)
	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// Create a namespace.
	_, err := upsertTestNamespace(a.RPC, "", "dc1", "ns1", nil)
	require.NoError(err)

	// Create some config entries.
	reqs := []structs.ConfigEntryRequest{
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name: "foo",
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "bar",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "baz",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	}
	for _, req := range reqs {
		out := false
		require.NoError(a.RPC("ConfigEntry.Apply", &req, &out))
	}

	// Try to delete an entry in the wrong namespace.
	{
		req, _ := http.NewRequest("DELETE", "/v1/config/service-defaults/bar", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.Config(resp, req)
		require.NoError(err)
	}
	// Make sure it's still there.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults/bar?ns=ns1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(err)

		value := obj.(structs.ConfigEntry)
		require.Equal(structs.ServiceDefaults, value.GetKind())
		entry := value.(*structs.ServiceConfigEntry)
		require.Equal(entry.Name, "bar")
	}
	// Delete an entry from the namespace.
	{
		req, _ := http.NewRequest("DELETE", "/v1/config/service-defaults/bar?ns=ns1", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.Config(resp, req)
		require.NoError(err)
	}
	// Get the remaining entry.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Datacenter:     "dc1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
		}
		var out structs.IndexedConfigEntries
		require.NoError(a.RPC("ConfigEntry.List", &args, &out))
		require.Equal(structs.ServiceDefaults, out.Kind)
		require.Len(out.Entries, 1)
		entry := out.Entries[0].(*structs.ServiceConfigEntry)
		require.Equal(entry.Name, "baz")
	}
}

func TestConfig_Apply_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	require := require.New(t)
	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// Create a namespace.
	_, err := upsertTestNamespace(a.RPC, "", "dc1", "ns1", nil)
	require.NoError(err)

	// Create some config entries.
	reqs := []structs.ConfigEntryRequest{
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:     "foo",
				Protocol: "http",
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "bar",
				Protocol:       "http",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	}
	for _, req := range reqs {
		out := false
		require.NoError(a.RPC("ConfigEntry.Apply", &req, &out))
	}

	// Create a new config entry named foo in a namespace.
	{
		body := bytes.NewBuffer([]byte(`
		{
			"Kind": "service-defaults",
			"Name": "foo",
			"Protocol": "tcp"
		}`))

		req, _ := http.NewRequest("PUT", "/v1/config?ns=ns1", body)
		resp := httptest.NewRecorder()
		_, err = a.srv.ConfigApply(resp, req)
		require.NoError(err)
		if resp.Code != 200 {
			t.Fatalf(resp.Body.String())
		}
	}

	// Get the entry.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults/foo?ns=ns1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(err)

		value := obj.(structs.ConfigEntry)
		require.Equal(structs.ServiceDefaults, value.GetKind())
		entry := value.(*structs.ServiceConfigEntry)
		require.Equal(entry.Name, "foo")
		require.Equal(entry.Protocol, "tcp")
	}

	// Get the entry in the default namespace and make sure it's unchanged.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults/foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(err)

		value := obj.(structs.ConfigEntry)
		require.Equal(structs.ServiceDefaults, value.GetKind())
		entry := value.(*structs.ServiceConfigEntry)
		require.Equal(entry.Name, "foo")
		require.Equal(entry.Protocol, "http")
	}
}
