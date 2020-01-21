// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"
)

func TestStore_ConfigEntry_DefaultNamespace(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	entry := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "invalid"},
	}

	// Shouldn't be able to create a config entry with invalid namespace.
	require.Error(s.EnsureConfigEntry(0, entry, &entry.EnterpriseMeta), "cannot insert config entry into invalid namespace")

	// Should be able to register with the default namespace.
	entry.EnterpriseMeta = *structs.DefaultEnterpriseMeta()
	err := s.EnsureConfigEntry(0, entry, &entry.EnterpriseMeta)
	require.NoError(err)

	// Retrieve the config entry and make sure it has the default namespace inferred.
	_, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", &entry.EnterpriseMeta)
	require.NoError(err)

	expected := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: *structs.DefaultEnterpriseMeta(),
	}
	require.Equal(expected, result)
}

func TestStore_ConfigEntryCreateGetDelete_Namespaced(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &agentpb.Namespace{
		Name: "product",
	}, false)
	require.NoError(err)

	expected := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}

	// Should be able to register .
	require.NoError(s.EnsureConfigEntry(1, expected, expected.GetEnterpriseMeta()))

	// Retrieve the config entry and make sure it has the default namespace inferred.
	idx, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", expected.GetEnterpriseMeta())
	require.NoError(err)
	require.Equal(uint64(1), idx)
	require.Equal(expected, result)

	// Delete.
	require.NoError(s.DeleteConfigEntry(2, structs.ServiceDefaults, "foo", expected.GetEnterpriseMeta()))

	idx, result, err = s.ConfigEntry(nil, structs.ServiceDefaults, "foo", expected.GetEnterpriseMeta())
	require.NoError(err)
	require.Equal(uint64(2), idx)
	require.Nil(result)
}

func TestStore_ConfigEntryCreateGet_Full_Namespaced(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &agentpb.Namespace{
		Name: "product",
	}, false)
	require.NoError(err)

	// Set up a watch.
	serviceConf := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	require.NoError(s.EnsureConfigEntry(1, serviceConf, serviceConf.GetEnterpriseMeta()))

	ws := memdb.NewWatchSet()
	_, _, err = s.ConfigEntry(ws, structs.ServiceDefaults, "foo", serviceConf.GetEnterpriseMeta())
	require.NoError(err)

	// Make an unrelated modification and make sure the watch doesn't fire.
	unrelated := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: "global",
		Config: map[string]interface{}{
			"DestinationServiceName": "foo",
		},
	}
	require.NoError(s.EnsureConfigEntry(2, unrelated, nil))
	require.False(watchFired(ws))

	// Update the watched config and make sure it fires.
	serviceConf.Protocol = "http"
	require.NoError(s.EnsureConfigEntry(3, serviceConf, serviceConf.GetEnterpriseMeta()))
	require.True(watchFired(ws))

	// Delete
	require.NoError(s.DeleteConfigEntry(4, structs.ServiceDefaults, "foo", serviceConf.GetEnterpriseMeta()))
}

func TestStore_ConfigEntries_SingleNamespace(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &agentpb.Namespace{
		Name: "product",
	}, false)
	require.NoError(err)

	// Create some config entries.
	entry1 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test1",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	entry3 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}

	require.NoError(s.EnsureConfigEntry(1, entry1, entry1.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(2, entry2, entry2.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(3, entry3, entry3.GetEnterpriseMeta()))

	// Get all entries from the custom namespace.
	ws := memdb.NewWatchSet()
	idx, entries, err := s.ConfigEntries(ws, &structs.EnterpriseMeta{Namespace: "product"})
	require.NoError(err)
	require.Equal(uint64(3), idx)
	require.Equal([]structs.ConfigEntry{entry1, entry2, entry3}, entries)

	// Watch should not have fired
	require.False(watchFired(ws))

	// Now make an update and make sure the watch fires.
	require.NoError(s.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		Protocol:       "tcp",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}, nil))
	require.True(watchFired(ws))

	// There should not be any entries in the default namespace
	_, entries, err = s.ConfigEntries(ws, structs.DefaultEnterpriseMeta())
	require.NoError(err)
	require.Len(entries, 0)
}

func TestStore_ConfigEntries_AllNamespaces(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	// Create custom namespaces.
	err := s.NamespaceWrite(0, &agentpb.Namespace{
		Name: "teamA",
	}, false)
	require.NoError(err)
	err = s.NamespaceWrite(1, &agentpb.Namespace{
		Name: "teamB",
	}, false)
	require.NoError(err)

	// Create some config entries.
	entry1 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "test1",
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamA"},
	}
	entry3 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamB"},
	}

	require.NoError(s.EnsureConfigEntry(2, entry1, entry1.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(3, entry2, entry2.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(4, entry3, entry3.GetEnterpriseMeta()))

	// Get all entries using the wildcard namespace.
	idx, entries, err := s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "*"})
	require.NoError(err)
	require.Equal(uint64(4), idx)
	require.Equal([]structs.ConfigEntry{entry1, entry2, entry3}, entries)

	// Get the entry in the default namespace.
	idx, entries, err = s.ConfigEntries(nil, structs.DefaultEnterpriseMeta())
	require.NoError(err)
	require.Equal(uint64(4), idx)
	require.Equal([]structs.ConfigEntry{entry1}, entries)

	// Get the entry in the teamA namespace.
	idx, entries, err = s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "teamA"})
	require.NoError(err)
	require.Equal(uint64(4), idx)
	require.Equal([]structs.ConfigEntry{entry2}, entries)

	// Get the entry in the teamB namespace.
	idx, entries, err = s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "teamB"})
	require.NoError(err)
	require.Equal(uint64(4), idx)
	require.Equal([]structs.ConfigEntry{entry3}, entries)
}

func TestStore_ConfigEntriesByKind_SingleNamespace(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &agentpb.Namespace{
		Name: "product",
	}, false)
	require.NoError(err)

	// Create some config entries.
	entry1 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           "global",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	entry3 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}

	require.NoError(s.EnsureConfigEntry(1, entry1, entry1.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(2, entry2, entry2.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(3, entry3, entry3.GetEnterpriseMeta()))

	// Get all entries from the custom namespace.
	ws := memdb.NewWatchSet()
	idx, entries, err := s.ConfigEntriesByKind(ws, structs.ServiceDefaults, &structs.EnterpriseMeta{Namespace: "product"})
	require.NoError(err)
	require.Equal(uint64(3), idx)
	require.Equal([]structs.ConfigEntry{entry2, entry3}, entries)

	idx, entries, err = s.ConfigEntriesByKind(ws, structs.ProxyDefaults, &structs.EnterpriseMeta{Namespace: "product"})
	require.NoError(err)
	require.Equal(uint64(3), idx)
	require.Equal([]structs.ConfigEntry{entry1}, entries)

	// Watch should not have fired
	require.False(watchFired(ws))

	// Now make an update and make sure the watch fires.
	require.NoError(s.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		Protocol:       "tcp",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}, nil))
	require.True(watchFired(ws))

	// There should not be any entries in the default namespace
	_, entries, err = s.ConfigEntriesByKind(ws, structs.ProxyDefaults, structs.DefaultEnterpriseMeta())
	require.NoError(err)
	require.Len(entries, 0)
	_, entries, err = s.ConfigEntriesByKind(ws, structs.ServiceDefaults, structs.DefaultEnterpriseMeta())
	require.NoError(err)
	require.Len(entries, 0)
}

func TestStore_ConfigEntriesByKind_AllNamespaces(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	// Create custom namespaces.
	err := s.NamespaceWrite(0, &agentpb.Namespace{
		Name: "teamA",
	}, false)
	require.NoError(err)
	err = s.NamespaceWrite(1, &agentpb.Namespace{
		Name: "teamB",
	}, false)
	require.NoError(err)

	// Create some config entries.
	entry1 := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: "proxy1",
	}
	entry2 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           "proxy2",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamA"},
	}
	entry3 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "test1",
	}
	entry4 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamA"},
	}
	entry5 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamB"},
	}

	require.NoError(s.EnsureConfigEntry(1, entry1, entry1.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(2, entry2, entry2.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(3, entry3, entry3.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(4, entry4, entry4.GetEnterpriseMeta()))
	require.NoError(s.EnsureConfigEntry(5, entry5, entry5.GetEnterpriseMeta()))

	// Get all entries using the wildcard namespace.
	{
		// Proxies
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &structs.EnterpriseMeta{Namespace: "*"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry1, entry2}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &structs.EnterpriseMeta{Namespace: "*"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry3, entry4, entry5}, entries)
	}

	// Get the entries in the default namespace.
	{
		// Proxies
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, structs.DefaultEnterpriseMeta())
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, structs.DefaultEnterpriseMeta())
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry3}, entries)
	}

	// Get the entries in the teamA namespace.
	{
		// Proxies
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &structs.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry2}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &structs.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry4}, entries)
	}

	// Get the entries in the teamB namespace.
	{
		// Proxies
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &structs.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry(nil), entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &structs.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry5}, entries)
	}
}

func TestStore_ConfigEntry_SnapshotRestore_Namespaced(t *testing.T) {
	require := require.New(t)
	s := testStateStore(t)

	// Create a custom namespace.
	idx := uint64(1)
	err := s.NamespaceWrite(idx, &agentpb.Namespace{
		Name: "product",
	}, false)
	require.NoError(err)

	// Create some config entries.
	entry1 := &structs.ServiceConfigEntry{
		Kind: structs.ProxyConfigGlobal,
		Name: structs.ProxyDefaults,
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}

	// Should be able to register.
	idx++
	require.NoError(s.EnsureConfigEntry(idx, entry1, entry1.GetEnterpriseMeta()))
	idx++
	require.NoError(s.EnsureConfigEntry(idx, entry2, entry2.GetEnterpriseMeta()))

	// Snapshot the config entry.
	snap := s.Snapshot()
	defer snap.Close()

	// Alter the real state store.
	idx++
	require.NoError(s.DeleteConfigEntry(idx, structs.ServiceDefaults, "foo", entry2.GetEnterpriseMeta()))

	// Verify the snapshot.
	if index := snap.LastIndex(); index != idx-1 {
		t.Fatalf("bad index: %d, expected %d", index, idx)
	}
	entries, err := snap.ConfigEntries()
	require.NoError(err)
	require.Equal([]structs.ConfigEntry{entry1, entry2}, entries)

	// Restore onto a new state store and verify the entries.
	{
		s := testStateStore(t)
		err := s.NamespaceWrite(1, &agentpb.Namespace{
			Name: "product",
		}, false)
		require.NoError(err)

		restore := s.Restore()
		for _, entry := range entries {
			if err := restore.ConfigEntry(entry); err != nil {
				t.Fatalf("err: %s", err)
			}
		}
		restore.Commit()

		// Check that the index was updated.
		if index := s.maxIndex(configTableName); index != idx-1 {
			t.Fatalf("bad index: %d", index)
		}

		// Get all entries using the wildcard namespace.
		_, entries, err := s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "*"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry1, entry2}, entries)

		// Get the entry in the default namespace.
		_, entries, err = s.ConfigEntries(nil, structs.DefaultEnterpriseMeta())
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry1}, entries)

		// Get the entry in the teamA namespace.
		_, entries, err = s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "product"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry2}, entries)
	}
}
