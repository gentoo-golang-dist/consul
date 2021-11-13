// +build consulent

package state

import (
	"fmt"
	"testing"
	"time"

	memdb "github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/proto/pbpartition"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestStore_EnsureConfigEntry_NamespacesAndPartitions(t *testing.T) {
	s := NewStateStore(nil)

	err := s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "ns1"}, false)
	require.NoError(t, err)

	err = s.PartitionWrite(1, &pbpartition.AdminPartition{Name: "ap1"})
	require.NoError(t, err)
	err = s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "ns1", Partition: "ap1"}, false)
	require.NoError(t, err)

	t.Run("insert into non-existent namespace", func(t *testing.T) {
		entry := &structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "invalid"},
		}
		err := s.EnsureConfigEntry(0, entry)
		testutil.RequireErrorContains(t, err, "cannot insert config entry into invalid namespace")
	})

	t.Run("insert into default namespace", func(t *testing.T) {
		entry := &structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		}
		err := s.EnsureConfigEntry(0, entry)
		require.NoError(t, err)

		_, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", &entry.EnterpriseMeta)
		require.NoError(t, err)

		expected := &structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		}
		require.Equal(t, expected, result)
	})

	t.Run("insert into non-default namespace", func(t *testing.T) {
		entry := &structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
		}
		err = s.EnsureConfigEntry(0, entry)
		require.NoError(t, err)

		_, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", &entry.EnterpriseMeta)
		require.NoError(t, err)

		expected := &structs.ServiceConfigEntry{
			Kind: structs.ServiceDefaults,
			Name: "foo",
			EnterpriseMeta: structs.EnterpriseMeta{
				Namespace: "ns1",
			},
		}
		require.Equal(t, expected, result)
	})

	t.Run("insert ProxyDefaults into non-default namespace", func(t *testing.T) {
		entry := &structs.ProxyConfigEntry{
			Kind: structs.ProxyDefaults,
			Name: structs.ProxyConfigGlobal,
			EnterpriseMeta: structs.EnterpriseMeta{
				Namespace: "ns1",
				Partition: pbpartition.DefaultName,
			},
		}
		err := s.EnsureConfigEntry(0, entry)
		testutil.RequireErrorContains(t, err, "must be in the default namespace")
	})

	t.Run("insert MeshConfig into non-default namespace", func(t *testing.T) {
		entry := &structs.MeshConfigEntry{
			EnterpriseMeta: structs.EnterpriseMeta{
				Namespace: "ns1",
				Partition: pbpartition.DefaultName,
			},
		}
		err := s.EnsureConfigEntry(0, entry)
		testutil.RequireErrorContains(t, err, "must be in the default namespace")
	})

	t.Run("insert PartitionExports into non-default namespace", func(t *testing.T) {
		entry := &structs.PartitionExportsConfigEntry{
			Name: pbpartition.DefaultName,
			EnterpriseMeta: structs.EnterpriseMeta{
				Namespace: "ns1",
				Partition: pbpartition.DefaultName,
			},
		}
		err := s.EnsureConfigEntry(0, entry)
		testutil.RequireErrorContains(t, err, "must be in the default namespace")
	})

	t.Run("insert into non-default partition", func(t *testing.T) {
		entry := &structs.ServiceConfigEntry{
			Kind: structs.ServiceDefaults,
			Name: "foo",
			EnterpriseMeta: structs.EnterpriseMeta{
				Partition: "ap1",
				Namespace: "ns1",
			},
		}
		err = s.EnsureConfigEntry(1, entry)
		require.NoError(t, err)

		_, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", &entry.EnterpriseMeta)
		require.NoError(t, err)

		expected := &structs.ServiceConfigEntry{
			Kind: structs.ServiceDefaults,
			Name: "foo",
			EnterpriseMeta: structs.EnterpriseMeta{
				Partition: "ap1",
				Namespace: "ns1",
			},
			RaftIndex: structs.RaftIndex{
				CreateIndex: 1,
				ModifyIndex: 1,
			},
		}
		require.Equal(t, expected, result)
	})
}

func TestStore_EnsureConfigEntry_WildcardNamespaceIsKindSpecific(t *testing.T) {
	s := testConfigStateStore(t)

	// Activate L7 across the board for the test to avoid heartache.
	require.NoError(t, s.EnsureConfigEntry(1, &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}))

	type testcase struct {
		entry structs.ConfigEntry
		ok    bool
	}

	cases := []testcase{
		{
			&structs.ProxyConfigEntry{
				Kind:           structs.ProxyDefaults,
				Name:           structs.ProxyConfigGlobal,
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
			},
			false,
		},
		{
			&structs.ServiceConfigEntry{
				Kind:           structs.ServiceDefaults,
				Name:           "foo",
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
			},
			false,
		},
		{
			&structs.ServiceResolverConfigEntry{
				Kind:           structs.ServiceResolver,
				Name:           "foo",
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
			},
			false,
		},
		{
			&structs.ServiceSplitterConfigEntry{
				Kind:           structs.ServiceSplitter,
				Name:           "foo",
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
				Splits: []structs.ServiceSplit{
					{Weight: 100},
				},
			},
			false,
		},
		{
			&structs.ServiceRouterConfigEntry{
				Kind:           structs.ServiceRouter,
				Name:           "foo",
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
				Routes: []structs.ServiceRoute{
					{
						Match: &structs.ServiceRouteMatch{
							HTTP: &structs.ServiceRouteHTTPMatch{
								PathPrefix: "/",
							},
						},
						Destination: &structs.ServiceRouteDestination{
							Service: "bar",
						},
					},
				},
			},
			false,
		},
		{
			&structs.IngressGatewayConfigEntry{
				Kind:           structs.IngressGateway,
				Name:           "foo",
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
				Listeners: []structs.IngressListener{
					{
						Port:     8080,
						Protocol: "http",
						Services: []structs.IngressService{
							{Name: "bar"},
						},
					},
				},
			},
			false,
		},
		{
			&structs.TerminatingGatewayConfigEntry{
				Kind:           structs.TerminatingGateway,
				Name:           "foo",
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
				Services: []structs.LinkedService{
					{Name: "bar"},
				},
			},
			false,
		},
		{
			&structs.ServiceIntentionsConfigEntry{
				Kind:           structs.ServiceIntentions,
				Name:           "foo",
				EnterpriseMeta: *structs.WildcardEnterpriseMetaInDefaultPartition(),
				Sources: []*structs.SourceIntention{
					{
						Name:   "bar",
						Action: structs.IntentionActionAllow,
					},
				},
			},
			true,
		},
	}

	for _, tc := range cases {
		tc := tc
		name := fmt.Sprintf("%s__%s__%s", tc.entry.GetKind(), tc.entry.GetEnterpriseMeta().NamespaceOrDefault(), tc.entry.GetName())
		t.Run(name, func(t *testing.T) {
			err := s.EnsureConfigEntry(1, tc.entry)
			if tc.ok {
				require.NoError(t, err)
			} else {
				testutil.RequireErrorContains(t, err, "cannot insert config entry into invalid namespace")
			}
		})
	}
}

func TestStore_ConfigEntryCreateGetDelete_NamespacesAndPartitions(t *testing.T) {
	s := NewStateStore(nil)

	var c indexCounter

	err := s.NamespaceWrite(c.Next(), &pbnamespace.Namespace{Name: "product"}, false)
	require.NoError(t, err)

	err = s.PartitionWrite(c.Next(), &pbpartition.AdminPartition{Name: "ap1"})
	require.NoError(t, err)

	ns2 := &pbnamespace.Namespace{Name: "product", Partition: "ap1"}
	err = s.NamespaceWrite(c.Next(), ns2, false)
	require.NoError(t, err)

	expected := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	require.NoError(t, s.EnsureConfigEntry(c.Next(), expected))

	entry2 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "foo",
		EnterpriseMeta: structs.EnterpriseMeta{
			Namespace: "product",
			Partition: "ap1",
		},
	}
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry2))

	t.Run("get the config entry", func(t *testing.T) {
		idx, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", expected.GetEnterpriseMeta())
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, expected, result)
	})

	t.Run("delete the config entry", func(t *testing.T) {
		err := s.DeleteConfigEntry(c.Next(), structs.ServiceDefaults, "foo", expected.GetEnterpriseMeta())
		require.NoError(t, err)

		idx, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", expected.GetEnterpriseMeta())
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Nil(t, result)
	})

	t.Run("get the config entry in partition ap1", func(t *testing.T) {
		idx, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", entry2.GetEnterpriseMeta())
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, entry2, result)
	})

	t.Run("delete the config entry in partition ap1", func(t *testing.T) {
		err := s.DeleteConfigEntry(c.Next(), structs.ServiceDefaults, "foo", entry2.GetEnterpriseMeta())
		require.NoError(t, err)

		idx, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", entry2.GetEnterpriseMeta())
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Nil(t, result)
	})
}

func TestStore_ConfigEntry_ProxyDefaults_CreateGetDelete(t *testing.T) {
	s := NewStateStore(nil)

	var c indexCounter

	err := s.NamespaceWrite(c.Next(), &pbnamespace.Namespace{Name: "product"}, false)
	require.NoError(t, err)

	err = s.PartitionWrite(c.Next(), &pbpartition.AdminPartition{Name: "ap1"})
	require.NoError(t, err)

	ns2 := &pbnamespace.Namespace{Name: "product", Partition: "ap1"}
	err = s.NamespaceWrite(c.Next(), ns2, false)
	require.NoError(t, err)

	entry := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: structs.EnterpriseMeta{},
	}
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry))

	entry2 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: structs.EnterpriseMeta{Partition: "ap1"},
	}
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry2))

	// Get using a non-default namespace should return the proxy-default from
	// the default namespace
	em := &structs.EnterpriseMeta{Namespace: "product"}

	t.Run("get the config entry", func(t *testing.T) {
		idx, result, err := s.ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, em)
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, entry, result)
	})

	t.Run("delete the config entry", func(t *testing.T) {
		err := s.DeleteConfigEntry(c.Next(), structs.ProxyDefaults, structs.ProxyConfigGlobal, em)
		require.NoError(t, err)

		idx, result, err := s.ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, em)
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Nil(t, result)
	})

	ap1 := &structs.EnterpriseMeta{Partition: "ap1", Namespace: "product"}

	t.Run("get the config entry in partition ap1", func(t *testing.T) {
		idx, result, err := s.ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, ap1)
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, entry2, result)
	})

	t.Run("delete the config entry in partition ap1", func(t *testing.T) {
		err := s.DeleteConfigEntry(c.Next(), structs.ProxyDefaults, structs.ProxyConfigGlobal, ap1)
		require.NoError(t, err)

		idx, result, err := s.ConfigEntry(nil, structs.ProxyDefaults, structs.ProxyConfigGlobal, ap1)
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Nil(t, result)
	})
}

func TestStore_ConfigEntryCreateGet_Full_Namespaced(t *testing.T) {
	require := require.New(t)
	s := testConfigStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(err)

	// Set up a watch.
	serviceConf := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "product"},
	}
	require.NoError(s.EnsureConfigEntry(1, serviceConf))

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
	require.NoError(s.EnsureConfigEntry(2, unrelated))
	require.False(watchFired(ws))

	// Update the watched config and make sure it fires.
	serviceConf.Protocol = "http"
	require.NoError(s.EnsureConfigEntry(3, serviceConf))
	require.True(watchFired(ws))

	// Delete
	require.NoError(s.DeleteConfigEntry(4, structs.ServiceDefaults, "foo", serviceConf.GetEnterpriseMeta()))
}

func TestStore_ConfigEntries_SingleNamespace(t *testing.T) {
	require := require.New(t)
	s := testConfigStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &pbnamespace.Namespace{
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

	require.NoError(s.EnsureConfigEntry(1, entry1))
	require.NoError(s.EnsureConfigEntry(2, entry2))
	require.NoError(s.EnsureConfigEntry(3, entry3))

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
	}))
	require.True(watchFired(ws))

	// There should not be any entries in the default namespace
	_, entries, err = s.ConfigEntries(ws, structs.DefaultEnterpriseMetaInDefaultPartition())
	require.NoError(err)
	require.Len(entries, 0)
}

func TestStore_ConfigEntries_AllNamespacesAndPartitions(t *testing.T) {
	s := NewStateStore(nil)

	var c indexCounter

	err := s.NamespaceWrite(c.Next(), &pbnamespace.Namespace{Name: "teamA"}, false)
	require.NoError(t, err)
	err = s.NamespaceWrite(c.Next(), &pbnamespace.Namespace{Name: "teamB"}, false)
	require.NoError(t, err)
	err = s.PartitionWrite(c.Next(), &pbpartition.AdminPartition{Name: "ap1"})
	require.NoError(t, err)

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
	entry4 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	}
	entry5 := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		EnterpriseMeta: structs.EnterpriseMeta{
			Namespace: pbnamespace.DefaultName,
			Partition: "ap1",
		},
	}
	entry6 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "test1",
		EnterpriseMeta: structs.EnterpriseMeta{
			Namespace: pbnamespace.DefaultName,
			Partition: "ap1",
		},
	}

	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry1))
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry2))
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry3))
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry4))
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry5))
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry6))

	t.Run("all entries using wildcard namespace", func(t *testing.T) {
		idx, entries, err := s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry4, entry1, entry2, entry3}, entries)
	})

	t.Run("entries in default namespace", func(t *testing.T) {
		idx, entries, err := s.ConfigEntries(nil, structs.DefaultEnterpriseMetaInDefaultPartition())
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry4, entry1}, entries)
	})

	t.Run("entries in teamA namespace", func(t *testing.T) {
		idx, entries, err := s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry2}, entries)
	})

	t.Run("entries in the teamB namespace", func(t *testing.T) {
		idx, entries, err := s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry3}, entries)
	})

	t.Run("entries in ap1 partition", func(t *testing.T) {
		em := &structs.EnterpriseMeta{Partition: "ap1", Namespace: "*"}
		idx, entries, err := s.ConfigEntries(nil, em)
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry5, entry6}, entries)
	})
}

func TestStore_ConfigEntriesByKind_SingleNamespace(t *testing.T) {
	require := require.New(t)
	s := testConfigStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(err)

	// Create some config entries.
	entry1 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           "global",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default"},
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

	require.NoError(s.EnsureConfigEntry(1, entry1))
	require.NoError(s.EnsureConfigEntry(2, entry2))
	require.NoError(s.EnsureConfigEntry(3, entry3))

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
	}))
	require.True(watchFired(ws))

	// There should not be any entries in the default namespace
	_, entries, err = s.ConfigEntriesByKind(ws, structs.ServiceDefaults, structs.DefaultEnterpriseMetaInDefaultPartition())
	require.NoError(err)
	require.Len(entries, 0)
}

func TestStore_ConfigEntriesByKind_AllNamespacesAndPartitions(t *testing.T) {
	s := NewStateStore(nil)

	err := s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "teamA"}, false)
	require.NoError(t, err)
	err = s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "teamB"}, false)
	require.NoError(t, err)
	err = s.PartitionWrite(2, &pbpartition.AdminPartition{Name: "ap1"})
	require.NoError(t, err)

	// Create some config entries.
	entry1 := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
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
	entry6 := &structs.ServiceResolverConfigEntry{
		Kind:           structs.ServiceResolver,
		Name:           "test4",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "teamA"},
		ConnectTimeout: 33 * time.Second,
	}
	entry7 := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		EnterpriseMeta: structs.EnterpriseMeta{
			Namespace: pbnamespace.DefaultName,
			Partition: "ap1",
		},
	}
	entry8 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "test1",
		EnterpriseMeta: structs.EnterpriseMeta{
			Namespace: pbnamespace.DefaultName,
			Partition: "ap1",
		},
	}

	require.NoError(t, s.EnsureConfigEntry(1, entry1))
	require.NoError(t, s.EnsureConfigEntry(3, entry3))
	require.NoError(t, s.EnsureConfigEntry(4, entry4))
	require.NoError(t, s.EnsureConfigEntry(5, entry5))
	require.NoError(t, s.EnsureConfigEntry(6, entry6))
	require.NoError(t, s.EnsureConfigEntry(7, entry7))
	require.NoError(t, s.EnsureConfigEntry(8, entry8))

	t.Run("get with wildcard namespace", func(t *testing.T) {
		// Proxies
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &structs.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.ElementsMatch(t, []structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &structs.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.ElementsMatch(t, []structs.ConfigEntry{entry3, entry4, entry5}, entries)

		// Invalid kind - "service"
		_, entries, err = s.ConfigEntriesByKind(nil, "service", structs.WildcardEnterpriseMetaInDefaultPartition())
		require.NoError(t, err)
		require.Empty(t, entries)
	})

	t.Run("get with default namespace", func(t *testing.T) {
		// Proxies
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, structs.DefaultEnterpriseMetaInDefaultPartition())
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, structs.DefaultEnterpriseMetaInDefaultPartition())
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry3}, entries)
	})

	t.Run("get with teamA namespace", func(t *testing.T) {
		// ProxyDefaults is always in the default namespace
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &structs.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &structs.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry4}, entries)
	})

	t.Run("get with teamB namespace", func(t *testing.T) {
		// ProxyDefaults is always in the default namespace
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &structs.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &structs.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry5}, entries)
	})
}

func TestStore_ConfigEntry_SnapshotRestore_Namespaced(t *testing.T) {
	require := require.New(t)
	s := testConfigStateStore(t)

	// Create a custom namespace.
	idx := uint64(1)
	err := s.NamespaceWrite(idx, &pbnamespace.Namespace{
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
	require.NoError(s.EnsureConfigEntry(idx, entry1))
	idx++
	require.NoError(s.EnsureConfigEntry(idx, entry2))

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
		s := testConfigStateStore(t)
		err := s.NamespaceWrite(1, &pbnamespace.Namespace{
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
		if index := s.maxIndex(tableConfigEntries); index != idx-1 {
			t.Fatalf("bad index: %d", index)
		}

		// Get all entries using the wildcard namespace.
		_, entries, err := s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "*"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry1, entry2}, entries)

		// Get the entry in the default namespace.
		_, entries, err = s.ConfigEntries(nil, structs.DefaultEnterpriseMetaInDefaultPartition())
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry1}, entries)

		// Get the entry in the teamA namespace.
		_, entries, err = s.ConfigEntries(nil, &structs.EnterpriseMeta{Namespace: "product"})
		require.NoError(err)
		require.Equal([]structs.ConfigEntry{entry2}, entries)
	}
}

func TestStore_ConfigEntry_Enterprise_GraphValidation(t *testing.T) {
	type tcase struct {
		entries        []structs.ConfigEntry
		op             func(t *testing.T, s *Store) error
		expectErr      string
		expectGraphErr bool
	}

	// defaultMeta := structs.EnterpriseMeta{Namespace: "default"}
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	// barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	type resolverOpt func(res *structs.ServiceResolverConfigEntry)

	genResolver := func(service, namespace string, opts ...resolverOpt) *structs.ServiceResolverConfigEntry {
		entry := &structs.ServiceResolverConfigEntry{
			Kind:           structs.ServiceResolver,
			Name:           service,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: namespace},
			ConnectTimeout: 33 * time.Second,
		}

		for _, opt := range opts {
			opt(entry)
		}

		return entry
	}

	versionedSubsetsOpt := func() resolverOpt {
		return func(res *structs.ServiceResolverConfigEntry) {
			res.Subsets = map[string]structs.ServiceResolverSubset{
				"v1": {
					Filter: "Service.Meta.version == v1",
				},
				"v2": {
					Filter: "Service.Meta.version == v2",
				},
			}
		}
	}

	versionedSubsetsAltOpt := func() resolverOpt {
		return func(res *structs.ServiceResolverConfigEntry) {
			res.Subsets = map[string]structs.ServiceResolverSubset{
				"v3": {
					Filter: "Service.Meta.version == v3",
				},
				"v4": {
					Filter: "Service.Meta.version == v4",
				},
			}
		}
	}

	failoverOpt := func(service, namespace, subset string) resolverOpt {
		return func(res *structs.ServiceResolverConfigEntry) {
			res.Failover = map[string]structs.ServiceResolverFailover{
				"*": {
					Service:       service,
					Namespace:     namespace,
					ServiceSubset: subset,
				},
			}
		}
	}

	redirectOpt := func(service, namespace, subset string) resolverOpt {
		return func(res *structs.ServiceResolverConfigEntry) {
			res.Redirect = &structs.ServiceResolverRedirect{
				Service:       service,
				Namespace:     namespace,
				ServiceSubset: subset,
			}
		}
	}

	serviceDefaults := func(service, namespace, protocol string) *structs.ServiceConfigEntry {
		return &structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           service,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: namespace},
			Protocol:       protocol,
		}
	}

	serviceSplitter := func(service, namespace string, mod func(*structs.ServiceSplitterConfigEntry)) *structs.ServiceSplitterConfigEntry {
		splitter := &structs.ServiceSplitterConfigEntry{
			Kind:           structs.ServiceSplitter,
			Name:           service,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: namespace},
		}

		if mod != nil {
			mod(splitter)
		}

		return splitter
	}

	setupSubsetSplit := func(splitter *structs.ServiceSplitterConfigEntry) {
		splitter.Splits = []structs.ServiceSplit{
			{Weight: 90, ServiceSubset: "v1"},
			{Weight: 10, ServiceSubset: "v2"},
		}
	}

	proxyConfig := func(protocol string) *structs.ProxyConfigEntry {
		return &structs.ProxyConfigEntry{
			Kind: structs.ProxyDefaults,
			Name: structs.ProxyConfigGlobal,
			Config: map[string]interface{}{
				"protocol": protocol,
			},
		}
	}

	serviceRouter := func(service, namespace string, routes ...structs.ServiceRoute) *structs.ServiceRouterConfigEntry {
		entry := &structs.ServiceRouterConfigEntry{
			Kind:           structs.ServiceRouter,
			Name:           service,
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: namespace},
			Routes:         routes,
		}
		return entry
	}

	serviceHTTPPathRoute := func(path string, dest *structs.ServiceRouteDestination) structs.ServiceRoute {
		return structs.ServiceRoute{
			Match: &structs.ServiceRouteMatch{
				HTTP: &structs.ServiceRouteHTTPMatch{
					PathExact: path,
				},
			},
			Destination: dest,
		}
	}

	routeToSubset := func(subset string) *structs.ServiceRouteDestination {
		return &structs.ServiceRouteDestination{
			ServiceSubset: subset,
		}
	}

	routeToNamespace := func(namespace string) *structs.ServiceRouteDestination {
		return &structs.ServiceRouteDestination{
			Namespace: namespace,
		}
	}

	cases := map[string]tcase{
		"namespaces are part of speculative compilation": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				genResolver("main", "foo", versionedSubsetsOpt()),    // foo/main has v1/v2
				genResolver("main", "bar", versionedSubsetsAltOpt()), // bar/main has v3/v4
				serviceSplitter("main", "foo", setupSubsetSplit),
				serviceRouter("main", "foo",
					serviceHTTPPathRoute("/other", routeToNamespace("bar")),
				),
			},
			op: func(t *testing.T, s *Store) error {
				// deleting bar/web's resolver should be fine
				return s.DeleteConfigEntry(0, structs.ServiceResolver, "main",
					&structs.EnterpriseMeta{Namespace: "bar"})
			},
		},
		// ensures we don't pickup the default proto for the same named
		// service in the default namespace
		"splitter fails without default protocol": {
			entries: []structs.ConfigEntry{
				// this is in the wrong ns and wont count
				serviceDefaults("main", "default", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceSplitter("main", "foo", setupSubsetSplit)
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		// ensures that we do find the service config and use it from our own ns
		"splitter works with http protocol": {
			entries: []structs.ConfigEntry{
				// loses out to service-defaults
				proxyConfig("tcp"),
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceSplitter("main", "foo", setupSubsetSplit)
				return s.EnsureConfigEntry(0, entry)
			},
		},
		// basic test for namespaced defaults/splitter/resolver
		"splitter works with http protocol (from proxy-defaults)": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceSplitter("main", "foo", setupSubsetSplit)
				return s.EnsureConfigEntry(0, entry)
			},
		},
		// ensures that validating the router finds the correct
		// service defaults and fails it.
		"router fails with tcp protocol": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "tcp"),
				serviceDefaults("main", "bar", "tcp"),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceRouter("main", "foo", serviceHTTPPathRoute("/other", routeToNamespace("bar")))
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		// ensures that we pickup on the inconsistent protocols when resolving
		// the route destinations across namespaces.
		"router fails with inconsistent protocol of destination": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				serviceDefaults("main", "bar", "tcp"),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceRouter("main", "foo", serviceHTTPPathRoute("/other", routeToNamespace("bar")))
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "uses inconsistent protocols",
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		// ensures that splitter in namespace X that "links" to a service/resolver
		// in namespace Y prevents removal of the service defaults entry that types
		// the traffic as http. This change would disable the advanced routing
		"cannot remove default protocol after splitter created": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceSplitter("main", "bar", func(splitter *structs.ServiceSplitterConfigEntry) {
					splitter.Splits = []structs.ServiceSplit{
						{Weight: 90, Service: "main", Namespace: "foo", ServiceSubset: "v1"},
						{Weight: 10, Service: "main", Namespace: "foo", ServiceSubset: "v2"},
					}
				}),
			},
			op: func(t *testing.T, s *Store) error {
				return s.DeleteConfigEntry(0, structs.ServiceDefaults, "main", &fooMeta)
			},
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		// ensures that the global proxy defaults cannot be removed when a splitter is relying
		// on that for the protocol to gain advanced routing features
		"cannot remove global default protocol after splitter created": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceSplitter("main", "foo", setupSubsetSplit),
			},
			op: func(t *testing.T, s *Store) error {
				return s.DeleteConfigEntry(0, structs.ProxyDefaults, structs.ProxyConfigGlobal, structs.DefaultEnterpriseMetaInDefaultPartition())
			},
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		"can remove global default protocol after splitter created if service default overrides it": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceSplitter("main", "foo", setupSubsetSplit),
			},
			op: func(t *testing.T, s *Store) error {
				return s.DeleteConfigEntry(0, structs.ProxyDefaults, structs.ProxyConfigGlobal, nil)
			},
		},
		"cannot change to tcp protocol after splitter created": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceSplitter("main", "foo", setupSubsetSplit),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceDefaults("main", "foo", "tcp")
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		"cannot remove default protocol after router created": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceRouter("main", "foo", serviceHTTPPathRoute("/v1", routeToSubset("v1"))),
			},
			op: func(t *testing.T, s *Store) error {
				return s.DeleteConfigEntry(0, structs.ServiceDefaults, "main", &fooMeta)
			},
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		"cannot change to tcp protocol after router created": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceRouter("main", "foo", serviceHTTPPathRoute("/v1", routeToSubset("v1"))),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceDefaults("main", "foo", "tcp")
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"cannot split to a service using tcp": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				serviceDefaults("other", "bar", "tcp"),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceSplitter("main", "foo", func(splitter *structs.ServiceSplitterConfigEntry) {
					splitter.Splits = []structs.ServiceSplit{
						{Weight: 90},
						{Weight: 10, Service: "other", Namespace: "bar"},
					}
				})
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "uses inconsistent protocols",
			expectGraphErr: true,
		},
		"cannot route to a service using tcp": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				serviceDefaults("main", "bar", "tcp"),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceRouter("main", "foo", serviceHTTPPathRoute("/other", routeToNamespace("bar")))
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "uses inconsistent protocols",
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"cannot failover to a service using a different protocol": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "grpc"),
				serviceDefaults("other", "bar", "tcp"),
				genResolver("main", "foo"),
			},
			op: func(t *testing.T, s *Store) error {
				entry := genResolver("main", "foo", failoverOpt("other", "bar", ""))
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "uses inconsistent protocols",
			expectGraphErr: true,
		},
		"cannot redirect to a service using a different protocol": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "grpc"),
				serviceDefaults("other", "foo", "grpc"),
				serviceDefaults("other", "bar", "tcp"),
				genResolver("main", "foo"),
			},
			op: func(t *testing.T, s *Store) error {
				entry := genResolver("main", "foo", redirectOpt("other", "bar", ""))
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      "uses inconsistent protocols",
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"redirect to a subset that does exist is fine": {
			entries: []structs.ConfigEntry{
				genResolver("other", "bar", versionedSubsetsOpt()),
			},
			op: func(t *testing.T, s *Store) error {
				entry := genResolver("main", "foo", redirectOpt("other", "bar", "v2"))
				return s.EnsureConfigEntry(0, entry)
			},
		},
		"cannot redirect to a subset that does not exist": {
			entries: []structs.ConfigEntry{
				genResolver("other", "bar", versionedSubsetsOpt()),
			},
			op: func(t *testing.T, s *Store) error {
				entry := genResolver("main", "foo", redirectOpt("other", "bar", "v3"))
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      `does not have a subset named "v3"`,
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"cannot introduce circular resolver redirect": {
			entries: []structs.ConfigEntry{
				genResolver("other", "bar", redirectOpt("main", "foo", "")),
			},
			op: func(t *testing.T, s *Store) error {
				entry := genResolver("main", "foo", redirectOpt("other", "bar", ""))
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      `detected circular resolver redirect`,
			expectGraphErr: true,
		},
		"cannot introduce circular split": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				serviceSplitter("other", "bar", func(splitter *structs.ServiceSplitterConfigEntry) {
					splitter.Splits = []structs.ServiceSplit{
						{Weight: 100, Service: "main", Namespace: "foo"},
					}
				}),
			},
			op: func(t *testing.T, s *Store) error {
				entry := serviceSplitter("main", "foo", func(splitter *structs.ServiceSplitterConfigEntry) {
					splitter.Splits = []structs.ServiceSplit{
						{Weight: 100, Service: "other", Namespace: "bar"},
					}
				})
				return s.EnsureConfigEntry(0, entry)
			},
			expectErr:      `detected circular reference`,
			expectGraphErr: true,
		},
	}

	for name, tc := range cases {
		name := name
		tc := tc

		t.Run(name, func(t *testing.T) {
			s := testConfigStateStore(t)
			require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, false))
			require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "bar"}, false))

			for _, entry := range tc.entries {
				// ensure we normalize the entries - this would normally be done in RPC code
				require.NoError(t, entry.Normalize())
				require.NoError(t, s.EnsureConfigEntry(1, entry))
			}

			err := tc.op(t, s)
			if tc.expectErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectErr)
				_, ok := err.(*structs.ConfigEntryGraphError)
				if tc.expectGraphErr {
					require.True(t, ok, "%T is not a *ConfigEntryGraphError", err)
				} else {
					require.False(t, ok, "did not expect a *ConfigEntryGraphError here: %v", err)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestStore_EnsureConfigEntry_ValidateGatewayNamesCannotBeShared_Enterprise(t *testing.T) {
	s := testConfigStateStore(t)

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: fooMeta.Namespace}, true))
	require.NoError(t, s.PartitionWrite(2, &pbpartition.AdminPartition{Name: "ap1"}))

	ingress := &structs.IngressGatewayConfigEntry{
		Kind:           structs.IngressGateway,
		Name:           "gateway",
		EnterpriseMeta: defaultMeta,
	}
	require.NoError(t, s.EnsureConfigEntry(0, ingress))

	tgate1 := structs.TerminatingGatewayConfigEntry{
		Kind:           structs.TerminatingGateway,
		Name:           "gateway",
		EnterpriseMeta: defaultMeta,
	}
	// Cannot have 2 gateways with same service name and namespace
	require.Error(t, s.EnsureConfigEntry(1, &tgate1))

	// Adding the terminating gateway to a different namespace (foo) should work
	tgate2 := tgate1
	tgate2.EnterpriseMeta = fooMeta
	require.NoError(t, s.EnsureConfigEntry(2, &tgate2))

	// Adding an ingress gateway with the same name to namespace foo should not work
	ingress.EnterpriseMeta = fooMeta
	require.Error(t, s.EnsureConfigEntry(3, ingress))

	// Adding the gateway to a different partition should work
	tgate3 := tgate1
	tgate3.EnterpriseMeta.Partition = "ap1"
	require.NoError(t, s.EnsureConfigEntry(4, &tgate3))

	// Deleting the terminating gateway from namespace foo should allow the ingress gateway to be registered there
	require.NoError(t, s.DeleteConfigEntry(5, structs.TerminatingGateway, "gateway", &fooMeta))
	require.NoError(t, s.EnsureConfigEntry(6, ingress))
}

func TestStore_ReadDiscoveryChainConfigEntries_Enterprise(t *testing.T) {
	type testCase struct {
		name   string
		seed   []structs.ConfigEntry
		expect []ConfigEntryKindName
		idx    uint64
	}

	testPartitions := []string{"vms", "k8s", "nomad", "heroku", "elsewhere"}

	run := func(t *testing.T, tc testCase) {
		s := testConfigStateStore(t)

		var idx uint64 = 1
		for _, partition := range testPartitions {
			require.NoError(t, s.PartitionWrite(idx, &pbpartition.AdminPartition{Name: partition}))
			idx++
		}

		for _, entry := range tc.seed {
			require.NoError(t, s.EnsureConfigEntry(idx, entry))
			idx++
		}

		idx, entrySet, err := s.readDiscoveryChainConfigEntries(nil, "main", nil, nil)
		require.NoError(t, err)
		require.Equal(t, tc.idx, idx)
		got := entrySetToKindNames(entrySet)
		require.ElementsMatch(t, tc.expect, got)
	}

	tt := []testCase{
		{
			name: "kitchen-sink",
			seed: []structs.ConfigEntry{
				// Setup:
				// default/main -> route to -> vms/main
				// vms/main -> split to ->  k8s/main
				// k8s/main -> redirect to ->  nomad/main
				// nomad/main -> failover to -> heroku/main
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "tcp",
					},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "default"},
				},
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "tcp",
					},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "vms"},
				},
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "tcp",
					},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "k8s"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "default"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "vms"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "k8s"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "nomad"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "heroku"},
				},
				&structs.ServiceRouterConfigEntry{
					Kind: structs.ServiceRouter,
					Name: "main",
					Routes: []structs.ServiceRoute{
						{
							Match: &structs.ServiceRouteMatch{
								HTTP: &structs.ServiceRouteHTTPMatch{
									PathExact: "/new",
								},
							},
							Destination: &structs.ServiceRouteDestination{
								Service:   "main",
								Partition: "vms",
							},
						},
					},
				},
				&structs.ServiceSplitterConfigEntry{
					Kind:           structs.ServiceSplitter,
					Name:           "main",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "vms"},
					Splits: []structs.ServiceSplit{
						{
							Service: "main",
							Weight:  50,
						},
						{
							Service:   "main",
							Partition: "k8s",
							Weight:    50,
						},
					},
				},
				&structs.ServiceResolverConfigEntry{
					Kind:           structs.ServiceResolver,
					Name:           "main",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "k8s"},
					Redirect: &structs.ServiceResolverRedirect{
						Service:   "main",
						Partition: "nomad",
					},
				},
				&structs.ServiceResolverConfigEntry{
					Kind:           structs.ServiceResolver,
					Name:           "main",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "nomad"},
					Failover: map[string]structs.ServiceResolverFailover{
						"*": {
							Service:   "main",
							Partition: "heroku",
						},
					},
				},
				&structs.ServiceResolverConfigEntry{
					Kind:           structs.ServiceResolver,
					Name:           "main",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "heroku"},
				},

				// Some ambiguously named decoys in another partition.
				// None of these should show up as related entries.
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "http",
					},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "elsewhere"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "elsewhere"},
				},
				&structs.ServiceRouterConfigEntry{
					Kind:           structs.ServiceRouter,
					Name:           "main",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "elsewhere"},
				},
				&structs.ServiceResolverConfigEntry{
					Kind:           structs.ServiceResolver,
					Name:           "main",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "elsewhere"},
					Subsets: map[string]structs.ServiceResolverSubset{
						"v2": {Filter: "Service.Meta.version == v2"},
					},
				},
				&structs.ServiceSplitterConfigEntry{
					Kind:           structs.ServiceSplitter,
					Name:           "main",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "elsewhere"},
					Splits: []structs.ServiceSplit{
						{Weight: 100},
					},
				},
			},
			idx: uint64(23), // 5 partitions, 18 non-decoy entries
			expect: []ConfigEntryKindName{
				NewConfigEntryKindName(structs.ProxyDefaults, "global", nil),
				NewConfigEntryKindName(structs.ProxyDefaults, "global", &structs.EnterpriseMeta{Partition: "vms"}),
				NewConfigEntryKindName(structs.ProxyDefaults, "global", &structs.EnterpriseMeta{Partition: "k8s"}),
				NewConfigEntryKindName(structs.ServiceDefaults, "main", nil),
				NewConfigEntryKindName(structs.ServiceDefaults, "main", &structs.EnterpriseMeta{Partition: "vms"}),
				NewConfigEntryKindName(structs.ServiceDefaults, "main", &structs.EnterpriseMeta{Partition: "k8s"}),
				NewConfigEntryKindName(structs.ServiceDefaults, "main", &structs.EnterpriseMeta{Partition: "nomad"}),
				NewConfigEntryKindName(structs.ServiceDefaults, "main", &structs.EnterpriseMeta{Partition: "heroku"}),
				NewConfigEntryKindName(structs.ServiceRouter, "main", nil),
				NewConfigEntryKindName(structs.ServiceSplitter, "main", &structs.EnterpriseMeta{Partition: "vms"}),
				NewConfigEntryKindName(structs.ServiceResolver, "main", &structs.EnterpriseMeta{Partition: "k8s"}),
				NewConfigEntryKindName(structs.ServiceResolver, "main", &structs.EnterpriseMeta{Partition: "nomad"}),
				NewConfigEntryKindName(structs.ServiceResolver, "main", &structs.EnterpriseMeta{Partition: "heroku"}),
			},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func testIndexerTableConfigEntries() map[string]indexerTestCase {
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: ConfigEntryKindName{
					Kind:           "Proxy-Defaults",
					Name:           "NaMe",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00proxy-defaults\x00name\x00"),
			},
			write: indexValue{
				source: &structs.ServiceConfigEntry{
					Name:           "NaMe",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00service-defaults\x00name\x00"),
			},
			prefix: []indexValue{
				{
					source:   "Ap1",
					expected: []byte("ap1\x00"),
				},
				{
					source:   structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00ns1\x00"),
				},
				{
					source: ConfigEntryKindQuery{
						Kind:           "Service-Defaults",
						EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00ns1\x00service-defaults\x00"),
				},
			},
		},
		indexKind: {
			read: indexValue{
				source: ConfigEntryKindQuery{
					Kind:           "Service-Defaults",
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00service-defaults\x00"),
			},
			writeMulti: indexValueMulti{
				source: &structs.ServiceConfigEntry{
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: [][]byte{
					[]byte("ap1\x00ns1\x00service-defaults\x00"),
					[]byte("ap1\x00*\x00service-defaults\x00"),
				},
			},
		},
	}
}

func TestStore_ExportingPartitions(t *testing.T) {
	s := NewStateStore(nil)

	// Setup:
	// - ap1 partition exporting to default and ap2 partitions
	// - ap2 partition exporting to ap1 partition
	{
		err := s.PartitionWrite(1, &pbpartition.AdminPartition{Name: "ap1"})
		require.NoError(t, err)

		entry := &structs.PartitionExportsConfigEntry{
			Name: "ap1",
			Services: []structs.ExportedService{
				{
					Name: "db",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "default",
						},
						{
							Partition: "ap2",
						},
					},
				},
				{
					Name: "cache",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "ap2",
						},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap1"),
		}
		err = s.EnsureConfigEntry(2, entry)
		require.NoError(t, err)

		err = s.PartitionWrite(3, &pbpartition.AdminPartition{Name: "ap2"})
		require.NoError(t, err)

		entry = &structs.PartitionExportsConfigEntry{
			Name: "ap2",
			Services: []structs.ExportedService{
				{
					Name: "billing",
					Consumers: []structs.ServiceConsumer{
						{
							Partition: "ap1",
						},
						{
							Partition: "default",
						},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("ap2"),
		}
		err = s.EnsureConfigEntry(4, entry)
		require.NoError(t, err)
	}

	type testCase struct {
		partition string
		expect    []string
		idx       uint64
	}

	run := func(t *testing.T, tc testCase) {
		ws := memdb.NewWatchSet()
		idx, partitions, err := s.ExportingPartitions(ws, tc.partition)
		require.NoError(t, err)
		require.Equal(t, tc.idx, idx)
		require.Equal(t, tc.expect, partitions)
	}

	cases := []testCase{
		{
			partition: "ap1",
			expect:    []string{"ap2"},
			idx:       4,
		},
		{
			partition: "ap2",
			expect:    []string{"ap1"},
			idx:       2,
		},
		{
			partition: "default",
			expect:    []string{"ap1", "ap2"},
			idx:       4,
		},
	}

	for _, tc := range cases {
		t.Run(tc.partition, func(t *testing.T) {
			run(t, tc)
		})
	}
}
