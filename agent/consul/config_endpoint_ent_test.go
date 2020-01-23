// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"
)

func TestConfigEntry_Apply_Namespaced(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Create a service config entry through an RPC.
	updated := &structs.ServiceConfigEntry{
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	args := structs.ConfigEntryRequest{
		Datacenter: "dc1",
		Entry:      updated,
	}
	out := false
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	require.True(t, out)

	// Ensure it was created in the state store.
	state := s1.fsm.State()
	_, entry, err := state.ConfigEntry(nil, structs.ServiceDefaults, "foo", updated.GetEnterpriseMeta())
	require.NoError(t, err)

	serviceConf, ok := entry.(*structs.ServiceConfigEntry)
	require.True(t, ok)
	require.Equal(t, "foo", serviceConf.Name)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)

	// Update it.
	updated = &structs.ServiceConfigEntry{
		Name: "foo",
		MeshGateway: structs.MeshGatewayConfig{
			Mode: structs.MeshGatewayModeLocal,
		},
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	args = structs.ConfigEntryRequest{
		Datacenter: "dc1",
		Op:         structs.ConfigEntryUpsertCAS,
		Entry:      updated,
	}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	require.False(t, out)

	args.Entry.GetRaftIndex().ModifyIndex = serviceConf.ModifyIndex
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &args, &out))
	require.True(t, out)

	// Ensure the update happened.
	state = s1.fsm.State()
	_, entry, err = state.ConfigEntry(nil, structs.ServiceDefaults, "foo", updated.GetEnterpriseMeta())
	require.NoError(t, err)

	serviceConf, ok = entry.(*structs.ServiceConfigEntry)
	require.True(t, ok)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)
	require.Equal(t, "foo", serviceConf.Name)
	require.Equal(t, "", serviceConf.Protocol)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)
}

func TestConfigEntry_Get_Namespaced(t *testing.T) {
	t.Parallel()

	require := require.New(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Create a namespaced service in the state store to look up.
	entry := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	state := s1.fsm.State()
	require.NoError(state.EnsureConfigEntry(2, entry, nil))

	args := structs.ConfigEntryQuery{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		Datacenter:     s1.config.Datacenter,
		EnterpriseMeta: entry.EnterpriseMeta,
	}
	var out structs.ConfigEntryResponse
	require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.Get", &args, &out))

	serviceConf, ok := out.Entry.(*structs.ServiceConfigEntry)
	require.True(ok)
	require.Equal("foo", serviceConf.Name)
	require.Equal(structs.ServiceDefaults, serviceConf.Kind)
}

func TestConfigEntry_List_Namespaced(t *testing.T) {
	t.Parallel()

	require := require.New(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Create some dummy services in the state store to look up.
	state := s1.fsm.State()
	entries := structs.IndexedConfigEntries{
		Entries: []structs.ConfigEntry{
			&structs.ServiceConfigEntry{
				Kind: structs.ServiceDefaults,
				Name: "a",
			},
			&structs.ServiceConfigEntry{
				Kind: structs.ServiceDefaults,
				Name: "b",
			},
			&structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           "c",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			&structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           "d",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		},
	}
	require.NoError(state.EnsureConfigEntry(1, entries.Entries[0], nil))
	require.NoError(state.EnsureConfigEntry(2, entries.Entries[1], nil))
	require.NoError(state.EnsureConfigEntry(3, entries.Entries[2], nil))
	require.NoError(state.EnsureConfigEntry(4, entries.Entries[3], nil))

	// List all entries using the wildcard namespace first.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Datacenter:     "dc1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}
		var out structs.IndexedConfigEntries
		require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))

		expected := structs.IndexedConfigEntries{
			Entries: entries.Entries,
		}
		expected.Kind = structs.ServiceDefaults
		expected.QueryMeta = out.QueryMeta
		require.Equal(expected, out)
	}

	// List entries in the default namespace.
	{
		args := structs.ConfigEntryQuery{
			Kind:       structs.ServiceDefaults,
			Datacenter: "dc1",
		}
		var out structs.IndexedConfigEntries
		require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))

		expected := structs.IndexedConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[0], entries.Entries[1]},
		}
		expected.Kind = structs.ServiceDefaults
		expected.QueryMeta = out.QueryMeta
		require.Equal(expected, out)
	}

	// List entries in the custom namespace.
	{
		args := structs.ConfigEntryQuery{
			Kind:           structs.ServiceDefaults,
			Datacenter:     "dc1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}
		var out structs.IndexedConfigEntries
		require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.List", &args, &out))

		expected := structs.IndexedConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[2], entries.Entries[3]},
		}
		expected.Kind = structs.ServiceDefaults
		expected.QueryMeta = out.QueryMeta
		require.Equal(expected, out)
	}
}

func TestConfigEntry_ListAll_Namespaced(t *testing.T) {
	t.Parallel()

	require := require.New(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Create some dummy services in the state store to look up.
	state := s1.fsm.State()
	entries := structs.IndexedConfigEntries{
		Entries: []structs.ConfigEntry{
			&structs.ProxyConfigEntry{
				Kind: structs.ProxyDefaults,
				Name: "a",
			},
			&structs.ServiceConfigEntry{
				Kind: structs.ServiceDefaults,
				Name: "b",
			},
			&structs.ProxyConfigEntry{
				Kind:           structs.ProxyDefaults,
				Name:           "c",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
			&structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           "d",
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
			},
		},
	}
	require.NoError(state.EnsureConfigEntry(1, entries.Entries[0], nil))
	require.NoError(state.EnsureConfigEntry(2, entries.Entries[1], nil))
	require.NoError(state.EnsureConfigEntry(3, entries.Entries[2], nil))
	require.NoError(state.EnsureConfigEntry(4, entries.Entries[3], nil))

	// List all entries using the wildcard namespace first.
	{
		args := structs.DCSpecificRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))

		expected := structs.IndexedGenericConfigEntries{
			Entries: entries.Entries,
		}
		expected.QueryMeta = out.QueryMeta
		require.Equal(expected, out)
	}

	// List entries in the default namespace.
	{
		args := structs.DCSpecificRequest{
			Datacenter: "dc1",
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))

		expected := structs.IndexedGenericConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[0], entries.Entries[1]},
		}
		expected.QueryMeta = out.QueryMeta
		require.Equal(expected, out)
	}

	// List entries in the custom namespace.
	{
		args := structs.DCSpecificRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		}
		var out structs.IndexedGenericConfigEntries
		require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.ListAll", &args, &out))

		expected := structs.IndexedGenericConfigEntries{
			Entries: []structs.ConfigEntry{entries.Entries[2], entries.Entries[3]},
		}
		expected.QueryMeta = out.QueryMeta
		require.Equal(expected, out)
	}
}

func TestConfigEntry_Delete_Namespaced(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Create a dummy service in the state store to look up.
	entry := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	state := s1.fsm.State()
	require.NoError(t, state.EnsureConfigEntry(1, entry, entry.GetEnterpriseMeta()))

	// Verify it's there.
	_, existing, err := state.ConfigEntry(nil, structs.ServiceDefaults, "foo", entry.GetEnterpriseMeta())
	require.NoError(t, err)

	serviceConf, ok := existing.(*structs.ServiceConfigEntry)
	require.True(t, ok)
	require.Equal(t, "foo", serviceConf.Name)
	require.Equal(t, structs.ServiceDefaults, serviceConf.Kind)

	// Delete.
	args := structs.ConfigEntryRequest{
		Datacenter: "dc1",
		Entry:      entry,
	}
	args.Entry = entry
	var out struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "ConfigEntry.Delete", &args, &out))

	// Verify the entry was deleted.
	_, existing, err = s1.fsm.State().ConfigEntry(nil, structs.ServiceDefaults, "foo", entry.GetEnterpriseMeta())
	require.NoError(t, err)
	require.Nil(t, existing)
}

func TestConfigEntry_ResolveServiceConfig_Namespaced(t *testing.T) {
	t.Parallel()
	require := require.New(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Create dummy proxy/service configs in the state store to look up.
	state := s1.fsm.State()
	require.NoError(state.EnsureConfigEntry(1, &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		Config: map[string]interface{}{
			"foo": 1,
		},
	}, nil))
	require.NoError(state.EnsureConfigEntry(2, &structs.ServiceConfigEntry{
		Kind:     structs.ServiceDefaults,
		Name:     "foo",
		Protocol: "http",
	}, nil))
	require.NoError(state.EnsureConfigEntry(3, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "bar",
		Protocol:       "http",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}, nil))
	require.NoError(state.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "baz",
		Protocol:       "grpc",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}, nil))

	// Make a service request with one upstream in the namespace and one upstream outside it.
	args := structs.ServiceConfigRequest{
		Name:           "bar",
		Datacenter:     s1.config.Datacenter,
		Upstreams:      []string{"foo", "baz"},
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	var out structs.ServiceConfigResponse
	require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.ResolveServiceConfig", &args, &out))

	expected := structs.ServiceConfigResponse{
		ProxyConfig: map[string]interface{}{
			"foo":      int64(1),
			"protocol": "http",
		},
		UpstreamConfigs: map[string]map[string]interface{}{
			"baz": map[string]interface{}{
				"protocol": "grpc",
			},
		},
		// Don't know what this is deterministically
		QueryMeta: out.QueryMeta,
	}
	require.Equal(expected, out)

	// Check the generated proxy config against the one from proxy-defaults.
	_, entry, err := s1.fsm.State().ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, structs.DefaultEnterpriseMeta())
	require.NoError(err)
	require.NotNil(entry)
	proxyConf, ok := entry.(*structs.ProxyConfigEntry)
	require.True(ok)
	require.Equal(map[string]interface{}{"foo": 1}, proxyConf.Config)
}

func TestConfigEntry_ResolveServiceConfig_CrossNamespace(t *testing.T) {
	t.Parallel()
	require := require.New(t)

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Create dummy proxy/service configs in the state store to look up.
	state := s1.fsm.State()
	require.NoError(state.EnsureConfigEntry(1, &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		Config: map[string]interface{}{
			"foo": 1,
		},
	}, nil))
	require.NoError(state.EnsureConfigEntry(2, &structs.ServiceConfigEntry{
		Kind:     structs.ServiceDefaults,
		Name:     "foo",
		Protocol: "http",
	}, nil))
	require.NoError(state.EnsureConfigEntry(3, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "bar",
		Protocol:       "http",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}, nil))
	require.NoError(state.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "baz",
		Protocol:       "grpc",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
	}, nil))

	upstreamSid := structs.NewServiceID("baz", &structs.EnterpriseMeta{Namespace: "bar"})

	// Make a service request with one upstream in the namespace and one upstream outside it.
	args := structs.ServiceConfigRequest{
		Name:           "bar",
		Datacenter:     s1.config.Datacenter,
		UpstreamIDs:    []structs.ServiceID{upstreamSid},
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	var out structs.ServiceConfigResponse
	require.NoError(msgpackrpc.CallWithCodec(codec, "ConfigEntry.ResolveServiceConfig", &args, &out))

	expected := structs.ServiceConfigResponse{
		ProxyConfig: map[string]interface{}{
			"foo":      int64(1),
			"protocol": "http",
		},
		UpstreamIDConfigs: structs.UpstreamConfigs{
			structs.UpstreamConfig{
				Upstream: upstreamSid,
				Config: map[string]interface{}{
					"protocol": "grpc",
				},
			},
		},
		// Don't know what this is deterministically
		QueryMeta: out.QueryMeta,
	}
	require.Equal(expected, out)

	// Check the generated proxy config against the one from proxy-defaults.
	_, entry, err := s1.fsm.State().ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, structs.DefaultEnterpriseMeta())
	require.NoError(err)
	require.NotNil(entry)
	proxyConf, ok := entry.(*structs.ProxyConfigEntry)
	require.True(ok)
	require.Equal(map[string]interface{}{"foo": 1}, proxyConf.Config)
}
