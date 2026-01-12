//go:build consulent

package agent

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/testrpc"
)

// Test that multitenancy works correctly (partitions and namespaces)
func TestConfig_Get_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	writeReq := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name: "part1",
		},
	}
	a.rpcClientPartitions.Write(context.Background(), &writeReq)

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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "baz",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name: "bar",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "", // normalize to default partition
						},
						Action: structs.IntentionActionAllow,
					},
					{
						Name: "baz",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "part2",
						},
						Action: structs.IntentionActionAllow,
					},
				},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name: "bar",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "", // normalize to partition part1
						},
						Action: structs.IntentionActionAllow,
					},
					{
						Name: "baz",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "part2",
						},
						Action: structs.IntentionActionAllow,
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1",
				},
			},
		},
	}
	for _, req := range reqs {
		out := false
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &req, &out))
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

	// Intentions

	t.Run("cannot use wildcard partition", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions?partition=*", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.Config(resp, req)
		require.Contains(t, err.Error(), "Cannot use a wildcard partition with this endpoint")
	})

	t.Run("list intentions in default partition", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.([]structs.ConfigEntry)
		require.Len(t, value, 1)
		require.Equal(t, "foo", value[0].(*structs.ServiceIntentionsConfigEntry).Name)
		require.Equal(t, "default", value[0].(*structs.ServiceIntentionsConfigEntry).Partition)
		expectSources := []*structs.SourceIntention{
			{
				Name: "bar",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default", // normalized to default
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
			{
				Name: "baz",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part2",
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
		}
		require.Equal(t, expectSources, value[0].(*structs.ServiceIntentionsConfigEntry).Sources)
	})

	t.Run("list intentions in custom partition", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions?partition=part1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.([]structs.ConfigEntry)
		require.Len(t, value, 1)
		require.Equal(t, "foo", value[0].(*structs.ServiceIntentionsConfigEntry).Name)
		require.Equal(t, "part1", value[0].(*structs.ServiceIntentionsConfigEntry).Partition)
		expectSources := []*structs.SourceIntention{
			{
				Name: "bar",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1", // normalized to part1
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
			{
				Name: "baz",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part2",
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
		}
		require.Equal(t, expectSources, value[0].(*structs.ServiceIntentionsConfigEntry).Sources)
	})

	t.Run("get a single intention in custom partition", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions/foo?partition=part1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.(*structs.ServiceIntentionsConfigEntry)
		require.Equal(t, "foo", value.Name)
		require.Equal(t, "part1", value.Partition)
		expectSources := []*structs.SourceIntention{
			{
				Name: "bar",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1", // normalized to part1
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
			{
				Name: "baz",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part2",
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
		}
		require.Equal(t, expectSources, value.Sources)
	})
}

func TestConfig_Delete_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	writeReq := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name: "part1",
		},
	}
	a.rpcClientPartitions.Write(context.Background(), &writeReq)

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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceConfigEntry{
				Name:           "baz",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name: "bar",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "", // normalize to default partition
						},
						Action: structs.IntentionActionAllow,
					},
					{
						Name: "baz",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "part2",
						},
						Action: structs.IntentionActionAllow,
					},
				},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name: "bar",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "", // normalize to partition part1
						},
						Action: structs.IntentionActionAllow,
					},
					{
						Name: "baz",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "part2",
						},
						Action: structs.IntentionActionAllow,
					},
				},
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1",
				},
			},
		},
	}
	for _, req := range reqs {
		out := false
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &req, &out))
	}

	// Try to delete an entry in the wrong namespace.
	{
		req, _ := http.NewRequest("DELETE", "/v1/config/service-defaults/bar", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.Config(resp, req)
		require.NoError(t, err)
	}
	// Make sure it's still there.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults/bar?ns=ns1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.(structs.ConfigEntry)
		require.Equal(t, structs.ServiceDefaults, value.GetKind())
		entry := value.(*structs.ServiceConfigEntry)
		require.Equal(t, entry.Name, "bar")
	}
	// Delete an entry from the namespace.
	{
		req, _ := http.NewRequest("DELETE", "/v1/config/service-defaults/bar?ns=ns1", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.Config(resp, req)
		require.NoError(t, err)
	}
	// Get the remaining entry.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Datacenter:     "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
		}
		var out structs.IndexedConfigEntries
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.List", &args, &out))
		require.Equal(t, structs.ServiceDefaults, out.Kind)
		require.Len(t, out.Entries, 1)
		entry := out.Entries[0].(*structs.ServiceConfigEntry)
		require.Equal(t, entry.Name, "baz")
	}

	// Intentions

	// Delete entry from default partition
	{
		req, _ := http.NewRequest("DELETE", "/v1/config/service-intentions/foo", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.Config(resp, req)
		require.NoError(t, err)
	}
	// Confirm part1/foo still exists
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions?partition=part1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.([]structs.ConfigEntry)
		require.Len(t, value, 1)
	}
	// Delete entry from custom partition
	{
		req, _ := http.NewRequest("DELETE", "/v1/config/service-intentions/foo?partition=part1", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.Config(resp, req)
		require.NoError(t, err)
	}
	// Confirm part1/foo is gone
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions?partition=part1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)
		require.Empty(t, obj)
	}
}

func TestConfig_Apply_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	writeReq := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name: "part1",
		},
	}
	a.rpcClientPartitions.Write(context.Background(), &writeReq)

	// Create a namespace.
	_, err := upsertTestNamespace(a.RPC, "", "dc1", "ns1", nil)
	require.NoError(t, err)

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
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
			},
		},
		{
			Datacenter: "dc1",
			Entry: &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: "foo",
				Sources: []*structs.SourceIntention{
					{
						Name: "bar",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "", // normalize to default partition
						},
						Action: structs.IntentionActionAllow,
					},
					{
						Name: "baz",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "part2",
						},
						Action: structs.IntentionActionAllow,
					},
				},
			},
		},
	}
	for _, req := range reqs {
		out := false
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &req, &out))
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
		require.NoError(t, err)
		if resp.Code != 200 {
			t.Fatalf("unexpected response code: %s", resp.Body.String())
		}
	}

	// Get the entry.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults/foo?ns=ns1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.(structs.ConfigEntry)
		require.Equal(t, structs.ServiceDefaults, value.GetKind())
		entry := value.(*structs.ServiceConfigEntry)
		require.Equal(t, entry.Name, "foo")
		require.Equal(t, entry.Protocol, "tcp")
	}

	// Get the entry in the default namespace and make sure it's unchanged.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-defaults/foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.(structs.ConfigEntry)
		require.Equal(t, structs.ServiceDefaults, value.GetKind())
		entry := value.(*structs.ServiceConfigEntry)
		require.Equal(t, entry.Name, "foo")
		require.Equal(t, entry.Protocol, "http")
	}

	// Create a new config entry named foo in a custom partition.
	{
		body := bytes.NewBuffer([]byte(`
		{
			"Kind": "service-intentions",
			"Name": "foo",
			"Sources": [
				{
					"Name": "bar",
					"Action": "allow"
				},
				{
					"Name": "baz",
					"Partition": "part2",
					"Action": "allow"
				}
			]
		}`))
		req, _ := http.NewRequest("PUT", "/v1/config?partition=part1", body)
		resp := httptest.NewRecorder()
		_, err = a.srv.ConfigApply(resp, req)
		require.NoError(t, err)
		if resp.Code != 200 {
			t.Fatalf("unexpected response code: %s", resp.Body.String())
		}
	}

	// Get the intention.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions/foo?partition=part1", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.(*structs.ServiceIntentionsConfigEntry)
		require.Equal(t, "foo", value.Name)
		require.Equal(t, "part1", value.Partition)
		expectSources := []*structs.SourceIntention{
			{
				Name: "bar",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part1", // normalized to part1
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
			{
				Name: "baz",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part2",
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
		}
		require.Equal(t, expectSources, value.Sources)
	}

	// Get the intention in the default partition and make sure it's unchanged.
	{
		req, _ := http.NewRequest("GET", "/v1/config/service-intentions/foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.Config(resp, req)
		require.NoError(t, err)

		value := obj.(*structs.ServiceIntentionsConfigEntry)
		require.Equal(t, "foo", value.Name)
		require.Equal(t, "default", value.Partition)
		expectSources := []*structs.SourceIntention{
			{
				Name: "bar",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default", // normalized to default
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
			{
				Name: "baz",
				Type: "consul",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "part2",
					Namespace: "default",
				},
				Precedence: 9,
				Action:     structs.IntentionActionAllow,
			},
		}
		require.Equal(t, expectSources, value.Sources)
	}
}

func TestConfig_Exported_Services_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	defer a.Shutdown()

	// Create partitions part1, part2
	partitionWriteReq := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name: "part1",
		},
	}
	a.rpcClientPartitions.Write(context.Background(), &partitionWriteReq)

	partitionWriteReq.Partition.Name = "part2"
	a.rpcClientPartitions.Write(context.Background(), &partitionWriteReq)

	{
		// Register exported services in default partition
		args := &structs.ExportedServicesConfigEntry{
			Name: "default",
			Services: []structs.ExportedService{
				{
					Name: "api",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
						{
							Peer: "west",
						},
						{
							Partition: "part1",
						},
						{
							Partition: "part2",
						},
					},
				},
				{
					Name: "db",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
						{
							Partition: "part1",
						},
					},
				},
				{
					Name: "frontend",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
					},
				},
				{
					Name: "backend",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "part1",
						},
					},
				},
			},
		}
		req := structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry:      args,
		}
		var configOutput bool
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &req, &configOutput))
		require.True(t, configOutput)

		// Register exported services in part1 partition
		args = &structs.ExportedServicesConfigEntry{
			Name: "part1",
			Services: []structs.ExportedService{
				{
					Name: "api",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
						{
							Peer: "west",
						},
						{
							Partition: "part2",
						},
						{
							Partition: "default",
						},
					},
				},
				{
					Name: "db",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
						{
							Partition: "part2",
						},
					},
				},
				{
					Name: "frontend",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
					},
				},
				{
					Name: "backend",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "part2",
						},
					},
				},
			},
		}
		req = structs.ConfigEntryRequest{
			Datacenter: "dc1",
			Entry:      args,
		}
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &req, &configOutput))
		require.True(t, configOutput)
	}

	t.Run("exported services default partition", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/exported-services", nil)
		resp := httptest.NewRecorder()
		raw, err := a.srv.ExportedServices(resp, req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.Code)

		services, ok := raw.([]api.ResolvedExportedService)
		require.True(t, ok)
		require.Len(t, services, 4)
		assertIndex(t, resp)

		expected := []api.ResolvedExportedService{
			{
				Service:   "api",
				Partition: "default",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Peers:      []string{"east", "west"},
					Partitions: []string{"part1", "part2"},
				},
			},
			{
				Service:   "backend",
				Partition: "default",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Partitions: []string{"part1"},
				},
			},
			{
				Service:   "db",
				Partition: "default",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Peers:      []string{"east"},
					Partitions: []string{"part1"},
				},
			},
			{
				Service:   "frontend",
				Partition: "default",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Peers: []string{"east"},
				},
			},
		}
		require.Equal(t, expected, services)
	})

	t.Run("exported services part1 partition", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/exported-services?partition=part1", nil)
		resp := httptest.NewRecorder()
		raw, err := a.srv.ExportedServices(resp, req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.Code)

		services, ok := raw.([]api.ResolvedExportedService)
		require.True(t, ok)
		require.Len(t, services, 4)
		assertIndex(t, resp)

		expected := []api.ResolvedExportedService{
			{
				Service:   "api",
				Partition: "part1",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Peers:      []string{"east", "west"},
					Partitions: []string{"default", "part2"},
				},
			},
			{
				Service:   "backend",
				Partition: "part1",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Partitions: []string{"part2"},
				},
			},
			{
				Service:   "db",
				Partition: "part1",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Peers:      []string{"east"},
					Partitions: []string{"part2"},
				},
			},
			{
				Service:   "frontend",
				Partition: "part1",
				Namespace: "default",
				Consumers: api.ResolvedConsumers{
					Peers: []string{"east"},
				},
			},
		}
		require.Equal(t, expected, services)
	})
}

func TestHTTP_ImportedServices_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// Create partitions
	writeReq := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name: "upstream",
		},
	}
	_, err := a.rpcClientPartitions.Write(context.Background(), &writeReq)
	require.NoError(t, err)

	writeReq = pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name: "downstream",
		},
	}
	_, err = a.rpcClientPartitions.Write(context.Background(), &writeReq)
	require.NoError(t, err)

	// Create exported-services config entry in upstream partition
	entry := &structs.ExportedServicesConfigEntry{
		Name: "upstream",
		Services: []structs.ExportedService{
			{
				Name:      "web",
				Namespace: "default",
				Consumers: []structs.ServiceConsumer{
					{Partition: "downstream"},
				},
			},
			{
				Name:      "api",
				Namespace: "default",
				Consumers: []structs.ServiceConsumer{
					{Partition: "downstream"},
				},
			},
		},
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "upstream"},
	}

	req := &structs.ConfigEntryRequest{
		Datacenter: "dc1",
		Entry:      entry,
	}
	var out bool
	require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", req, &out))

	t.Run("Get imported services for downstream partition", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/imported-services?partition=downstream", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		obj, err := a.srv.ImportedServices(resp, req)
		require.NoError(t, err)

		response := obj.(*api.ImportedServicesResponse)
		require.Equal(t, "downstream", response.Partition)
		require.Len(t, response.ImportedServices, 2)

		// Sort for consistent comparison
		expected := []api.ImportedService{
			{
				Service:         "api",
				Namespace:       "default",
				SourcePartition: "upstream",
			},
			{
				Service:         "web",
				Namespace:       "default",
				SourcePartition: "upstream",
			},
		}
		require.ElementsMatch(t, expected, response.ImportedServices)
	})

	t.Run("Get imported services for partition with no imports", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/imported-services?partition=upstream", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		obj, err := a.srv.ImportedServices(resp, req)
		require.NoError(t, err)

		response := obj.(*api.ImportedServicesResponse)
		require.Equal(t, "upstream", response.Partition)
		require.Empty(t, response.ImportedServices)
	})

	t.Run("Get imported services for default partition", func(t *testing.T) {
		req, err := http.NewRequest("GET", "/v1/imported-services", nil)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		obj, err := a.srv.ImportedServices(resp, req)
		require.NoError(t, err)

		response := obj.(*api.ImportedServicesResponse)
		require.Equal(t, "default", response.Partition)
		require.Empty(t, response.ImportedServices) // default partition has no imports in this test
	})
}
