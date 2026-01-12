// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent

package state

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/proto/private/prototest"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestStore_ConfigEntry_RateLimiter(t *testing.T) {
	s := testConfigStateStore(t)

	expected := &structs.RateLimitIPConfigEntry{
		Kind: structs.RateLimitIPConfig,
		Name: "cfg1",
	}

	// Create
	require.NoError(t, s.EnsureConfigEntry(1, expected))

	idx, config, err := s.ConfigEntry(nil, structs.RateLimitIPConfig, "cfg1", nil)
	require.NoError(t, err)
	require.Equal(t, uint64(1), idx)
	require.Equal(t, expected, config)

	// Update with invalid index
	another := &structs.RateLimitIPConfigEntry{
		Kind: structs.RateLimitIPConfig,
		Name: "cfg2",
	}
	err = s.EnsureConfigEntry(2, another)
	require.Error(t, err)

	// Entry should not be changed
	idx, config, err = s.ConfigEntry(nil, structs.RateLimitIPConfig, "cfg1", nil)
	require.NoError(t, err)
	require.Equal(t, uint64(1), idx)
	require.Equal(t, expected, config)

	// Update with invalid index
	updated := &structs.RateLimitIPConfigEntry{
		Kind: structs.RateLimitIPConfig,
		Name: "cfg1",
	}
	// Update with a valid index
	err = s.EnsureConfigEntry(3, updated)
	require.NoError(t, err)

	// Entry should be updated
	idx, _, err = s.ConfigEntry(nil, structs.RateLimitIPConfig, "cfg1", nil)
	require.NoError(t, err)
	require.Equal(t, uint64(3), idx)
}

func TestStore_EnsureConfigEntry_NamespacesAndPartitions(t *testing.T) {
	s := NewStateStore(nil)

	err := s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "ns1"}, false)
	require.NoError(t, err)

	err = s.PartitionWrite(1, &pbpartition.Partition{Name: "ap1"})
	require.NoError(t, err)
	err = s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "ns1", Partition: "ap1"}, false)
	require.NoError(t, err)

	t.Run("insert into non-existent namespace", func(t *testing.T) {
		entry := &structs.ServiceConfigEntry{
			Kind:           structs.ServiceDefaults,
			Name:           "foo",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "invalid"},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
		}
		err = s.EnsureConfigEntry(0, entry)
		require.NoError(t, err)

		_, result, err := s.ConfigEntry(nil, structs.ServiceDefaults, "foo", &entry.EnterpriseMeta)
		require.NoError(t, err)

		expected := &structs.ServiceConfigEntry{
			Kind: structs.ServiceDefaults,
			Name: "foo",
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "ns1",
			},
		}
		require.Equal(t, expected, result)
	})

	t.Run("insert ProxyDefaults into non-default namespace", func(t *testing.T) {
		entry := &structs.ProxyConfigEntry{
			Kind: structs.ProxyDefaults,
			Name: structs.ProxyConfigGlobal,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "ns1",
				Partition: pbpartition.DefaultName,
			},
		}
		err := s.EnsureConfigEntry(0, entry)
		testutil.RequireErrorContains(t, err, "must be in the default namespace")
	})

	t.Run("insert MeshConfig into non-default namespace", func(t *testing.T) {
		entry := &structs.MeshConfigEntry{
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "ns1",
				Partition: pbpartition.DefaultName,
			},
		}
		err := s.EnsureConfigEntry(0, entry)
		testutil.RequireErrorContains(t, err, "must be in the default namespace")
	})

	t.Run("insert ExportedServices into non-default namespace", func(t *testing.T) {
		entry := &structs.ExportedServicesConfigEntry{
			Name: pbpartition.DefaultName,
			EnterpriseMeta: acl.EnterpriseMeta{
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
			EnterpriseMeta: acl.EnterpriseMeta{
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
			EnterpriseMeta: acl.EnterpriseMeta{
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

	err = s.PartitionWrite(c.Next(), &pbpartition.Partition{Name: "ap1"})
	require.NoError(t, err)

	ns2 := &pbnamespace.Namespace{Name: "product", Partition: "ap1"}
	err = s.NamespaceWrite(c.Next(), ns2, false)
	require.NoError(t, err)

	expected := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}
	require.NoError(t, s.EnsureConfigEntry(c.Next(), expected))

	entry2 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "foo",
		EnterpriseMeta: acl.EnterpriseMeta{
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

	err = s.PartitionWrite(c.Next(), &pbpartition.Partition{Name: "ap1"})
	require.NoError(t, err)

	ns2 := &pbnamespace.Namespace{Name: "product", Partition: "ap1"}
	err = s.NamespaceWrite(c.Next(), ns2, false)
	require.NoError(t, err)

	entry := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: acl.EnterpriseMeta{},
	}
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry))

	entry2 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
	}
	require.NoError(t, s.EnsureConfigEntry(c.Next(), entry2))

	// Get using a non-default namespace should return the proxy-default from
	// the default namespace
	em := &acl.EnterpriseMeta{Namespace: "product"}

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

	ap1 := &acl.EnterpriseMeta{Partition: "ap1", Namespace: "product"}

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
	s := testConfigStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Set up a watch.
	serviceConf := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}
	require.NoError(t, s.EnsureConfigEntry(1, serviceConf))

	ws := memdb.NewWatchSet()
	_, _, err = s.ConfigEntry(ws, structs.ServiceDefaults, "foo", serviceConf.GetEnterpriseMeta())
	require.NoError(t, err)

	// Make an unrelated modification and make sure the watch doesn't fire.
	unrelated := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: "global",
		Config: map[string]interface{}{
			"DestinationServiceName": "foo",
		},
	}
	require.NoError(t, s.EnsureConfigEntry(2, unrelated))
	require.False(t, watchFired(ws))

	// Update the watched config and make sure it fires.
	serviceConf.Protocol = "http"
	require.NoError(t, s.EnsureConfigEntry(3, serviceConf))
	require.True(t, watchFired(ws))

	// Delete
	require.NoError(t, s.DeleteConfigEntry(4, structs.ServiceDefaults, "foo", serviceConf.GetEnterpriseMeta()))
}

func TestStore_ConfigEntries_SingleNamespace(t *testing.T) {
	s := testConfigStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Create some config entries.
	entry1 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test1",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}
	entry3 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}

	require.NoError(t, s.EnsureConfigEntry(1, entry1))
	require.NoError(t, s.EnsureConfigEntry(2, entry2))
	require.NoError(t, s.EnsureConfigEntry(3, entry3))

	// Get all entries from the custom namespace.
	ws := memdb.NewWatchSet()
	idx, entries, err := s.ConfigEntries(ws, &acl.EnterpriseMeta{Namespace: "product"})
	require.NoError(t, err)
	require.Equal(t, uint64(3), idx)
	require.Equal(t, []structs.ConfigEntry{entry1, entry2, entry3}, entries)

	// Watch should not have fired
	require.False(t, watchFired(ws))

	// Now make an update and make sure the watch fires.
	require.NoError(t, s.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		Protocol:       "tcp",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}))
	require.True(t, watchFired(ws))

	// There should not be any entries in the default namespace
	_, entries, err = s.ConfigEntries(ws, structs.DefaultEnterpriseMetaInDefaultPartition())
	require.NoError(t, err)
	require.Len(t, entries, 0)
}

func TestStore_ConfigEntries_AllNamespacesAndPartitions(t *testing.T) {
	s := NewStateStore(nil)

	var c indexCounter

	err := s.NamespaceWrite(c.Next(), &pbnamespace.Namespace{Name: "teamA"}, false)
	require.NoError(t, err)
	err = s.NamespaceWrite(c.Next(), &pbnamespace.Namespace{Name: "teamB"}, false)
	require.NoError(t, err)
	err = s.PartitionWrite(c.Next(), &pbpartition.Partition{Name: "ap1"})
	require.NoError(t, err)

	entry1 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "test1",
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "teamA"},
	}
	entry3 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "teamB"},
	}
	entry4 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           structs.ProxyConfigGlobal,
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
	}
	entry5 := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		EnterpriseMeta: acl.EnterpriseMeta{
			Namespace: pbnamespace.DefaultName,
			Partition: "ap1",
		},
	}
	entry6 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "test1",
		EnterpriseMeta: acl.EnterpriseMeta{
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
		idx, entries, err := s.ConfigEntries(nil, &acl.EnterpriseMeta{Namespace: "*"})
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
		idx, entries, err := s.ConfigEntries(nil, &acl.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry2}, entries)
	})

	t.Run("entries in the teamB namespace", func(t *testing.T) {
		idx, entries, err := s.ConfigEntries(nil, &acl.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry3}, entries)
	})

	t.Run("entries in ap1 partition", func(t *testing.T) {
		em := &acl.EnterpriseMeta{Partition: "ap1", Namespace: "*"}
		idx, entries, err := s.ConfigEntries(nil, em)
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Equal(t, []structs.ConfigEntry{entry5, entry6}, entries)
	})
}

func TestStore_ConfigEntriesByKind_SingleNamespace(t *testing.T) {
	s := testConfigStateStore(t)

	// Create a custom namespace.
	err := s.NamespaceWrite(0, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Create some config entries.
	entry1 := &structs.ProxyConfigEntry{
		Kind:           structs.ProxyDefaults,
		Name:           "global",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}
	entry3 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}

	require.NoError(t, s.EnsureConfigEntry(1, entry1))
	require.NoError(t, s.EnsureConfigEntry(2, entry2))
	require.NoError(t, s.EnsureConfigEntry(3, entry3))

	// Get all entries from the custom namespace.
	ws := memdb.NewWatchSet()
	idx, entries, err := s.ConfigEntriesByKind(ws, structs.ServiceDefaults, &acl.EnterpriseMeta{Namespace: "product"})
	require.NoError(t, err)
	require.Equal(t, uint64(3), idx)
	require.Equal(t, []structs.ConfigEntry{entry2, entry3}, entries)

	idx, entries, err = s.ConfigEntriesByKind(ws, structs.ProxyDefaults, &acl.EnterpriseMeta{Namespace: "product"})
	require.NoError(t, err)
	require.Equal(t, uint64(3), idx)
	require.Equal(t, []structs.ConfigEntry{entry1}, entries)

	// Watch should not have fired
	require.False(t, watchFired(ws))

	// Now make an update and make sure the watch fires.
	require.NoError(t, s.EnsureConfigEntry(4, &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test2",
		Protocol:       "tcp",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}))
	require.True(t, watchFired(ws))

	// There should not be any entries in the default namespace
	_, entries, err = s.ConfigEntriesByKind(ws, structs.ServiceDefaults, structs.DefaultEnterpriseMetaInDefaultPartition())
	require.NoError(t, err)
	require.Len(t, entries, 0)
}

func TestStore_ConfigEntriesByKind_AllNamespacesAndPartitions(t *testing.T) {
	s := NewStateStore(nil)

	err := s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "teamA"}, false)
	require.NoError(t, err)
	err = s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "teamB"}, false)
	require.NoError(t, err)
	err = s.PartitionWrite(2, &pbpartition.Partition{Name: "ap1"})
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
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "teamA"},
	}
	entry5 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "test3",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "teamB"},
	}
	entry6 := &structs.ServiceResolverConfigEntry{
		Kind:           structs.ServiceResolver,
		Name:           "test4",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "teamA"},
		ConnectTimeout: 33 * time.Second,
	}
	entry7 := &structs.ProxyConfigEntry{
		Kind: structs.ProxyDefaults,
		Name: structs.ProxyConfigGlobal,
		EnterpriseMeta: acl.EnterpriseMeta{
			Namespace: pbnamespace.DefaultName,
			Partition: "ap1",
		},
	}
	entry8 := &structs.ServiceConfigEntry{
		Kind: structs.ServiceDefaults,
		Name: "test1",
		EnterpriseMeta: acl.EnterpriseMeta{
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
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &acl.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.ElementsMatch(t, []structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &acl.EnterpriseMeta{Namespace: "*"})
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
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &acl.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &acl.EnterpriseMeta{Namespace: "teamA"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry4}, entries)
	})

	t.Run("get with teamB namespace", func(t *testing.T) {
		// ProxyDefaults is always in the default namespace
		_, entries, err := s.ConfigEntriesByKind(nil, structs.ProxyDefaults, &acl.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry1}, entries)

		// Services
		_, entries, err = s.ConfigEntriesByKind(nil, structs.ServiceDefaults, &acl.EnterpriseMeta{Namespace: "teamB"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry5}, entries)
	})
}

func TestStore_ConfigEntry_SnapshotRestore_Namespaced(t *testing.T) {
	s := testConfigStateStore(t)

	// Create a custom namespace.
	idx := uint64(1)
	err := s.NamespaceWrite(idx, &pbnamespace.Namespace{
		Name: "product",
	}, false)
	require.NoError(t, err)

	// Create some config entries.
	entry1 := &structs.ServiceConfigEntry{
		Kind: structs.ProxyConfigGlobal,
		Name: structs.ProxyDefaults,
	}
	entry2 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "foo",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "product"},
	}

	// Should be able to register.
	idx++
	require.NoError(t, s.EnsureConfigEntry(idx, entry1))
	idx++
	require.NoError(t, s.EnsureConfigEntry(idx, entry2))

	// Snapshot the config entry.
	snap := s.Snapshot()
	defer snap.Close()

	// Alter the real state store.
	idx++
	require.NoError(t, s.DeleteConfigEntry(idx, structs.ServiceDefaults, "foo", entry2.GetEnterpriseMeta()))

	// Verify the snapshot.
	if index := snap.LastIndex(); index != idx-1 {
		t.Fatalf("bad index: %d, expected %d", index, idx)
	}
	entries, err := snap.ConfigEntries()
	require.NoError(t, err)
	require.Equal(t, []structs.ConfigEntry{entry1, entry2}, entries)

	// Restore onto a new state store and verify the entries.
	{
		s := testConfigStateStore(t)
		err := s.NamespaceWrite(1, &pbnamespace.Namespace{
			Name: "product",
		}, false)
		require.NoError(t, err)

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
		_, entries, err := s.ConfigEntries(nil, &acl.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry1, entry2}, entries)

		// Get the entry in the default namespace.
		_, entries, err = s.ConfigEntries(nil, structs.DefaultEnterpriseMetaInDefaultPartition())
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry1}, entries)

		// Get the entry in the teamA namespace.
		_, entries, err = s.ConfigEntries(nil, &acl.EnterpriseMeta{Namespace: "product"})
		require.NoError(t, err)
		require.Equal(t, []structs.ConfigEntry{entry2}, entries)
	}
}

func TestStore_ConfigEntry_Enterprise_GraphValidation(t *testing.T) {
	ensureConfigEntry := func(s *Store, idx uint64, entry structs.ConfigEntry) error {
		if err := entry.Normalize(); err != nil {
			return err
		}
		if err := entry.Validate(); err != nil {
			return err
		}
		return s.EnsureConfigEntry(0, entry)
	}

	type tcase struct {
		entries        []structs.ConfigEntry
		opAdd          structs.ConfigEntry
		opDelete       configentry.KindName
		op             func(t *testing.T, s *Store) error
		expectErr      string
		expectGraphErr bool
	}

	EMPTY_KN := configentry.KindName{}

	run := func(t *testing.T, tc tcase) {
		s := testConfigStateStore(t)
		require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "ap1"}))
		require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "ap2"}))
		require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, false))
		require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "bar"}, false))

		for _, entry := range tc.entries {
			require.NoError(t, ensureConfigEntry(s, 1, entry))
		}

		nOps := 0
		if tc.opAdd != nil {
			nOps++
		}
		if tc.opDelete != EMPTY_KN {
			nOps++
		}
		if tc.op != nil {
			nOps++
		}
		require.Equal(t, 1, nOps, "exactly one operation is required")

		var err error
		switch {
		case tc.opAdd != nil:
			err = ensureConfigEntry(s, 0, tc.opAdd)
		case tc.opDelete != EMPTY_KN:
			kn := tc.opDelete
			err = s.DeleteConfigEntry(0, kn.Kind, kn.Name, &kn.EnterpriseMeta)
		case tc.op != nil:
			err = tc.op(t, s)
		default:
			t.Fatal("not possible")
		}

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
	}

	// defaultMeta := structs.EnterpriseMeta{Namespace: "default"}
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	// barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	type resolverOpt func(res *structs.ServiceResolverConfigEntry)

	genResolver := func(service, namespace string, opts ...resolverOpt) *structs.ServiceResolverConfigEntry {
		entry := &structs.ServiceResolverConfigEntry{
			Kind:           structs.ServiceResolver,
			Name:           service,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace},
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace},
			Protocol:       protocol,
		}
	}

	serviceSplitter := func(service, namespace string, mod func(*structs.ServiceSplitterConfigEntry)) *structs.ServiceSplitterConfigEntry {
		splitter := &structs.ServiceSplitterConfigEntry{
			Kind:           structs.ServiceSplitter,
			Name:           service,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace},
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

	proxyConfigWithPartition := func(partition, protocol string) *structs.ProxyConfigEntry {
		return &structs.ProxyConfigEntry{
			Kind:           structs.ProxyDefaults,
			Name:           structs.ProxyConfigGlobal,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
			Config: map[string]interface{}{
				"protocol": protocol,
			},
		}
	}

	proxyConfig := func(protocol string) *structs.ProxyConfigEntry {
		return proxyConfigWithPartition("default", protocol)
	}

	serviceRouter := func(service, namespace string, routes ...structs.ServiceRoute) *structs.ServiceRouterConfigEntry {
		entry := &structs.ServiceRouterConfigEntry{
			Kind:           structs.ServiceRouter,
			Name:           service,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace},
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
			// deleting bar/web's resolver should be fine
			opDelete: configentry.NewKindName(structs.ServiceResolver, "main", &acl.EnterpriseMeta{Namespace: "bar"}),
		},
		// ensures we don't pickup the default proto for the same named
		// service in the default namespace
		"splitter fails without default protocol": {
			entries: []structs.ConfigEntry{
				// this is in the wrong ns and wont count
				serviceDefaults("main", "default", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
			},
			opAdd:          serviceSplitter("main", "foo", setupSubsetSplit),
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
			opAdd: serviceSplitter("main", "foo", setupSubsetSplit),
		},
		// basic test for namespaced defaults/splitter/resolver
		"splitter works with http protocol (from proxy-defaults)": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
			},
			opAdd: serviceSplitter("main", "foo", setupSubsetSplit),
		},
		// ensures that validating the router finds the correct
		// service defaults and fails it.
		"router fails with tcp protocol": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "tcp"),
				serviceDefaults("main", "bar", "tcp"),
			},
			opAdd:          serviceRouter("main", "foo", serviceHTTPPathRoute("/other", routeToNamespace("bar"))),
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
			opAdd:          serviceRouter("main", "foo", serviceHTTPPathRoute("/other", routeToNamespace("bar"))),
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
			opDelete:       configentry.NewKindName(structs.ServiceDefaults, "main", &fooMeta),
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
			opDelete:       configentry.NewKindName(structs.ProxyDefaults, structs.ProxyConfigGlobal, structs.DefaultEnterpriseMetaInDefaultPartition()),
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
			opDelete: configentry.NewKindName(structs.ProxyDefaults, structs.ProxyConfigGlobal, nil),
		},
		"cannot change to tcp protocol after splitter created": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceSplitter("main", "foo", setupSubsetSplit),
			},
			opAdd:          serviceDefaults("main", "foo", "tcp"),
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		"cannot remove default protocol after router created": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceRouter("main", "foo", serviceHTTPPathRoute("/v1", routeToSubset("v1"))),
			},
			opDelete:       configentry.NewKindName(structs.ServiceDefaults, "main", &fooMeta),
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		"cannot change to tcp protocol after router created": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				genResolver("main", "foo", versionedSubsetsOpt()),
				serviceRouter("main", "foo", serviceHTTPPathRoute("/v1", routeToSubset("v1"))),
			},
			opAdd:          serviceDefaults("main", "foo", "tcp"),
			expectErr:      "does not permit advanced routing or splitting behavior",
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"cannot split to a service using tcp": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				serviceDefaults("other", "bar", "tcp"),
			},
			opAdd: serviceSplitter("main", "foo", func(splitter *structs.ServiceSplitterConfigEntry) {
				splitter.Splits = []structs.ServiceSplit{
					{Weight: 90},
					{Weight: 10, Service: "other", Namespace: "bar"},
				}
			}),
			expectErr:      "uses inconsistent protocols",
			expectGraphErr: true,
		},
		"cannot route to a service using tcp": {
			entries: []structs.ConfigEntry{
				serviceDefaults("main", "foo", "http"),
				serviceDefaults("main", "bar", "tcp"),
			},
			opAdd:          serviceRouter("main", "foo", serviceHTTPPathRoute("/other", routeToNamespace("bar"))),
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
			opAdd:          genResolver("main", "foo", failoverOpt("other", "bar", "")),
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
			opAdd:          genResolver("main", "foo", redirectOpt("other", "bar", "")),
			expectErr:      "uses inconsistent protocols",
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"redirect to a subset that does exist is fine": {
			entries: []structs.ConfigEntry{
				genResolver("other", "bar", versionedSubsetsOpt()),
			},
			opAdd: genResolver("main", "foo", redirectOpt("other", "bar", "v2")),
		},
		"cannot redirect to a subset that does not exist": {
			entries: []structs.ConfigEntry{
				genResolver("other", "bar", versionedSubsetsOpt()),
			},
			opAdd:          genResolver("main", "foo", redirectOpt("other", "bar", "v3")),
			expectErr:      `does not have a subset named "v3"`,
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"cannot introduce circular resolver redirect": {
			entries: []structs.ConfigEntry{
				genResolver("other", "bar", redirectOpt("main", "foo", "")),
			},
			opAdd:          genResolver("main", "foo", redirectOpt("other", "bar", "")),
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
			opAdd: serviceSplitter("main", "foo", func(splitter *structs.ServiceSplitterConfigEntry) {
				splitter.Splits = []structs.ServiceSplit{
					{Weight: 100, Service: "other", Namespace: "bar"},
				}
			}),
			expectErr:      `detected circular reference`,
			expectGraphErr: true,
		},
		// /////////////////////////////////////////////////
		"can peer export cross-dc redirect": {
			entries: []structs.ConfigEntry{
				&structs.ServiceResolverConfigEntry{
					Kind: "service-resolver",
					Name: "main",
					Redirect: &structs.ServiceResolverRedirect{
						Datacenter: "dc3",
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Partition: "ap2"}},
				}},
			},
		},
		"can peer export cross-dc failover": {
			entries: []structs.ConfigEntry{
				&structs.ServiceResolverConfigEntry{
					Kind: "service-resolver",
					Name: "main",
					Failover: map[string]structs.ServiceResolverFailover{
						"*": {
							Datacenters: []string{"dc3"},
						},
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Partition: "ap2"}},
				}},
			},
		},
		"cannot peer export cross-partition redirect": {
			entries: []structs.ConfigEntry{
				&structs.ServiceResolverConfigEntry{
					Kind: "service-resolver",
					Name: "main",
					Redirect: &structs.ServiceResolverRedirect{
						Service:   "other",
						Partition: "ap2",
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Peer: "my-peer"}},
				}},
			},
			expectErr: `contains cross-partition resolver redirect`,
		},
		"cannot peer export cross-partition redirect via wildcard": {
			entries: []structs.ConfigEntry{
				&structs.ServiceResolverConfigEntry{
					Kind: "service-resolver",
					Name: "main",
					Redirect: &structs.ServiceResolverRedirect{
						Service:   "other",
						Partition: "ap2",
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "*",
					Consumers: []structs.ServiceConsumer{{Peer: "my-peer"}},
				}},
			},
			expectErr: `contains cross-partition resolver redirect`,
		},
		"can partition export cross-partition redirect": {
			entries: []structs.ConfigEntry{
				&structs.ServiceResolverConfigEntry{
					Kind: "service-resolver",
					Name: "main",
					Redirect: &structs.ServiceResolverRedirect{
						Service:   "other",
						Partition: "ap2",
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Partition: "ap2"}},
				}},
			},
		},
		"cannot peer export cross-partition split": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				proxyConfigWithPartition("ap1", "http"),
				&structs.ServiceSplitterConfigEntry{
					Kind: "service-splitter",
					Name: "main",
					Splits: []structs.ServiceSplit{
						{
							Weight:    60,
							Service:   "main",
							Partition: "ap1",
						},
						{
							Weight:  40,
							Service: "other",
						},
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Peer: "my-peer"}},
				}},
			},
			expectErr: `contains cross-partition split destination`,
		},
		"cannot peer export cross-partition split via wildcard": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				proxyConfigWithPartition("ap1", "http"),
				&structs.ServiceSplitterConfigEntry{
					Kind: "service-splitter",
					Name: "main",
					Splits: []structs.ServiceSplit{
						{
							Weight:    60,
							Service:   "main",
							Partition: "ap1",
						},
						{
							Weight:  40,
							Service: "other",
						},
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "*",
					Consumers: []structs.ServiceConsumer{{Peer: "my-peer"}},
				}},
			},
			expectErr: `contains cross-partition split destination`,
		},
		"can peer export cross-partition split": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				proxyConfigWithPartition("ap1", "http"),
				&structs.ServiceSplitterConfigEntry{
					Kind: "service-splitter",
					Name: "main",
					Splits: []structs.ServiceSplit{
						{
							Weight:    60,
							Service:   "main",
							Partition: "ap1",
						},
						{
							Weight:  40,
							Service: "other",
						},
					},
				},
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Partition: "ap2"}},
				}},
			},
		},
		"cannot peer export cross-partition route": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				proxyConfigWithPartition("ap1", "http"),
				serviceRouter("main", "default", serviceHTTPPathRoute("/", &structs.ServiceRouteDestination{
					Service:   "main",
					Partition: "ap1",
				})),
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Peer: "my-peer"}},
				}},
			},
			expectErr: `contains cross-partition route destination`,
		},
		"cannot peer export cross-partition route via wildcard": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				proxyConfigWithPartition("ap1", "http"),
				serviceRouter("main", "default", serviceHTTPPathRoute("/", &structs.ServiceRouteDestination{
					Service:   "main",
					Partition: "ap1",
				})),
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "*",
					Consumers: []structs.ServiceConsumer{{Peer: "my-peer"}},
				}},
			},
			expectErr: `contains cross-partition route destination`,
		},
		"can peer export cross-partition route": {
			entries: []structs.ConfigEntry{
				proxyConfig("http"),
				proxyConfigWithPartition("ap1", "http"),
				serviceRouter("main", "default", serviceHTTPPathRoute("/", &structs.ServiceRouteDestination{
					Service:   "main",
					Partition: "ap1",
				})),
			},
			opAdd: &structs.ExportedServicesConfigEntry{
				Name: "default",
				Services: []structs.ExportedService{{
					Name:      "main",
					Consumers: []structs.ServiceConsumer{{Partition: "ap2"}},
				}},
			},
		},
		"can't redirect to a missing sameness group": {
			opAdd: &structs.ServiceResolverConfigEntry{
				Name: "test",
				Redirect: &structs.ServiceResolverRedirect{
					SamenessGroup: "group-1",
				},
			},
			expectGraphErr: true,
			expectErr:      `sameness group missing for service "test"`,
		},
		"can redirect to a sameness group": {
			entries: []structs.ConfigEntry{
				&structs.SamenessGroupConfigEntry{
					Name:         "group-1",
					IncludeLocal: true,
				},
			},
			opAdd: &structs.ServiceResolverConfigEntry{
				Name: "test",
				Redirect: &structs.ServiceResolverRedirect{
					SamenessGroup: "group-1",
				},
			},
		},
		"can't remove a sameness group referenced by a redirect": {
			entries: []structs.ConfigEntry{
				&structs.SamenessGroupConfigEntry{
					Name:         "group-1",
					IncludeLocal: true,
				},
				&structs.ServiceResolverConfigEntry{
					Name: "test",
					Redirect: &structs.ServiceResolverRedirect{
						SamenessGroup: "group-1",
					},
				},
			},
			opDelete:       configentry.NewKindName(structs.SamenessGroup, "group-1", nil),
			expectGraphErr: true,
			expectErr:      `sameness group missing for service "test"`,
		},
		"can't failover to a missing sameness group": {
			opAdd: &structs.ServiceResolverConfigEntry{
				Name: "test",
				Failover: map[string]structs.ServiceResolverFailover{
					"*": {SamenessGroup: "group-1"},
				},
			},
			expectGraphErr: true,
			expectErr:      `sameness group missing for service "test"`,
		},
		"can failover to a sameness group": {
			entries: []structs.ConfigEntry{
				&structs.SamenessGroupConfigEntry{
					Name:         "group-1",
					IncludeLocal: true,
				},
			},
			opAdd: &structs.ServiceResolverConfigEntry{
				Name: "test",
				Failover: map[string]structs.ServiceResolverFailover{
					"*": {SamenessGroup: "group-1"},
				},
			},
		},
		"can't remove a sameness group referenced by a failover": {
			entries: []structs.ConfigEntry{
				&structs.SamenessGroupConfigEntry{
					Name:         "group-1",
					IncludeLocal: true,
				},
				&structs.ServiceResolverConfigEntry{
					Name: "test",
					Failover: map[string]structs.ServiceResolverFailover{
						"*": {SamenessGroup: "group-1"},
					},
				},
			},
			opDelete:       configentry.NewKindName(structs.SamenessGroup, "group-1", nil),
			expectGraphErr: true,
			expectErr:      `sameness group missing for service "test"`,
		},
		"can't add a sameness group with duplicate partitions": {
			entries: []structs.ConfigEntry{
				&structs.SamenessGroupConfigEntry{
					Name:         "group-1",
					IncludeLocal: true,
				},
			},
			opAdd: &structs.SamenessGroupConfigEntry{
				Name:         "group-2",
				IncludeLocal: true,
			},
			expectErr: `members can only belong to a single sameness group, but partition "default" is shared between groups "group-1" and "group-2"`,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStore_EnsureConfigEntry_ValidateGatewayNamesCannotBeShared_Enterprise(t *testing.T) {
	s := testConfigStateStore(t)

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: fooMeta.Namespace}, true))
	require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "ap1"}))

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
	tgate3.Partition = "ap1"
	require.NoError(t, s.EnsureConfigEntry(4, &tgate3))

	// Deleting the terminating gateway from namespace foo should allow the ingress gateway to be registered there
	require.NoError(t, s.DeleteConfigEntry(5, structs.TerminatingGateway, "gateway", &fooMeta))
	require.NoError(t, s.EnsureConfigEntry(6, ingress))
}

func TestStore_ReadDiscoveryChainConfigEntries_Enterprise(t *testing.T) {
	type testCase struct {
		name   string
		seed   []structs.ConfigEntry
		expect []configentry.KindName
		idx    uint64
	}

	testPartitions := []string{"vms", "k8s", "nomad", "elsewhere"}

	run := func(t *testing.T, tc testCase) {
		s := testConfigStateStore(t)

		var idx uint64 = 1
		for _, partition := range testPartitions {
			require.NoError(t, s.PartitionWrite(idx, &pbpartition.Partition{Name: partition}))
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
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "tcp",
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "default"},
				},
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "tcp",
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "vms"},
				},
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "tcp",
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "k8s"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "default"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "vms"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "k8s"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "nomad"},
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
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "vms"},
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
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "k8s"},
					Redirect: &structs.ServiceResolverRedirect{
						Service:   "main",
						Partition: "nomad",
					},
				},
				&structs.ServiceResolverConfigEntry{
					Kind:           structs.ServiceResolver,
					Name:           "main",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "nomad"},
				},

				// Some ambiguously named decoys in another partition.
				// None of these should show up as related entries.
				&structs.ProxyConfigEntry{
					Kind: structs.ProxyDefaults,
					Name: structs.ProxyConfigGlobal,
					Config: map[string]interface{}{
						"protocol": "http",
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "elsewhere"},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "main",
					Protocol:       "http",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "elsewhere"},
				},
				&structs.ServiceRouterConfigEntry{
					Kind:           structs.ServiceRouter,
					Name:           "main",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "elsewhere"},
				},
				&structs.ServiceResolverConfigEntry{
					Kind:           structs.ServiceResolver,
					Name:           "main",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "elsewhere"},
					Subsets: map[string]structs.ServiceResolverSubset{
						"v2": {Filter: "Service.Meta.version == v2"},
					},
				},
				&structs.ServiceSplitterConfigEntry{
					Kind:           structs.ServiceSplitter,
					Name:           "main",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "elsewhere"},
					Splits: []structs.ServiceSplit{
						{Weight: 100},
					},
				},
			},
			idx: uint64(20), // 4 partitions, 16 non-decoy entries
			expect: []configentry.KindName{
				configentry.NewKindName(structs.ProxyDefaults, "global", nil),
				configentry.NewKindName(structs.ProxyDefaults, "global", &acl.EnterpriseMeta{Partition: "vms"}),
				configentry.NewKindName(structs.ProxyDefaults, "global", &acl.EnterpriseMeta{Partition: "k8s"}),
				configentry.NewKindName(structs.ServiceDefaults, "main", nil),
				configentry.NewKindName(structs.ServiceDefaults, "main", &acl.EnterpriseMeta{Partition: "vms"}),
				configentry.NewKindName(structs.ServiceDefaults, "main", &acl.EnterpriseMeta{Partition: "k8s"}),
				configentry.NewKindName(structs.ServiceDefaults, "main", &acl.EnterpriseMeta{Partition: "nomad"}),
				configentry.NewKindName(structs.ServiceRouter, "main", nil),
				configentry.NewKindName(structs.ServiceSplitter, "main", &acl.EnterpriseMeta{Partition: "vms"}),
				configentry.NewKindName(structs.ServiceResolver, "main", &acl.EnterpriseMeta{Partition: "k8s"}),
				configentry.NewKindName(structs.ServiceResolver, "main", &acl.EnterpriseMeta{Partition: "nomad"}),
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
				source: configentry.KindName{
					Kind:           "Proxy-Defaults",
					Name:           "NaMe",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00proxy-defaults\x00name\x00"),
			},
			write: indexValue{
				source: &structs.ServiceConfigEntry{
					Name:           "NaMe",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00service-defaults\x00name\x00"),
			},
			prefix: []indexValue{
				{
					source:   "Ap1",
					expected: []byte("ap1\x00"),
				},
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00ns1\x00"),
				},
				{
					source: ConfigEntryKindQuery{
						Kind:           "Service-Defaults",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00ns1\x00service-defaults\x00"),
				},
			},
		},
		indexKind: {
			read: indexValue{
				source: ConfigEntryKindQuery{
					Kind:           "Service-Defaults",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00service-defaults\x00"),
			},
			writeMulti: indexValueMulti{
				source: &structs.ServiceConfigEntry{
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: [][]byte{
					[]byte("ap1\x00ns1\x00service-defaults\x00"),
					[]byte("ap1\x00*\x00service-defaults\x00"),
					[]byte("*\x00*\x00service-defaults\x00"),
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
		err := s.PartitionWrite(1, &pbpartition.Partition{Name: "ap1"})
		require.NoError(t, err)

		entry := &structs.ExportedServicesConfigEntry{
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

		err = s.PartitionWrite(3, &pbpartition.Partition{Name: "ap2"})
		require.NoError(t, err)

		entry = &structs.ExportedServicesConfigEntry{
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
			idx:       4,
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

func TestStore_peersForService(t *testing.T) {
	// tests will always query for a service with:
	// - name: "foo"
	// - namespace: "ns"
	// - partition: "ap1"
	queryName := "foo"
	queryNamespace := "ns"
	queryPartition := "ap1"

	type testCase struct {
		name   string
		write  structs.ConfigEntry
		expect []string
	}

	cases := []testCase{
		{
			name:   "empty everything",
			expect: nil,
		},
		{
			name: "service is not exported",
			write: &structs.ExportedServicesConfigEntry{
				Name: queryPartition,
				Services: []structs.ExportedService{
					{
						Name:      "not-" + queryName,
						Namespace: queryNamespace,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "zip",
							},
						},
					},
					{
						Name:      structs.WildcardSpecifier,
						Namespace: "not-" + queryNamespace,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "zap",
							},
						},
					},
				},
			},
			expect: nil,
		},
		{
			name: "only collect peer names not partitions",
			write: &structs.ExportedServicesConfigEntry{
				Name: queryPartition,
				Services: []structs.ExportedService{
					{
						Name:      queryName,
						Namespace: queryNamespace,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "zip",
							},
							{
								Partition: "bad",
							},
							{
								Peer: "zap",
							},
						},
					},
				},
			},
			expect: []string{"zip", "zap"},
		},
		{
			name: "wildcard namespace matches",
			write: &structs.ExportedServicesConfigEntry{
				Name: queryPartition,
				Services: []structs.ExportedService{
					{
						Name:      "not-" + queryName,
						Namespace: queryNamespace,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "zip",
							},
						},
					},
					{
						Name:      structs.WildcardSpecifier,
						Namespace: structs.WildcardSpecifier,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "bar",
							},
							{
								Peer: "baz",
							},
						},
					},
				},
			},
			expect: []string{"bar", "baz"},
		},
		{
			name: "wildcard name takes precedence over wildcard namespace",
			write: &structs.ExportedServicesConfigEntry{
				Name: queryPartition,
				Services: []structs.ExportedService{
					{
						Name:      structs.WildcardSpecifier,
						Namespace: queryNamespace,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "zip",
							},
						},
					},
					{
						Name:      structs.WildcardSpecifier,
						Namespace: structs.WildcardSpecifier,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "bar",
							},
						},
					},
				},
			},
			expect: []string{"zip"},
		},
		{
			name: "exact name takes precedence over wildcards",
			write: &structs.ExportedServicesConfigEntry{
				Name: queryPartition,
				Services: []structs.ExportedService{
					{
						Name:      queryName,
						Namespace: queryNamespace,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "baz",
							},
						},
					},
					{
						Name:      structs.WildcardSpecifier,
						Namespace: queryNamespace,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "zip",
							},
						},
					},
					{
						Name:      structs.WildcardSpecifier,
						Namespace: structs.WildcardSpecifier,
						Consumers: []structs.ServiceConsumer{
							{
								Peer: "bar",
							},
						},
					},
				},
			},
			expect: []string{"baz"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := testStateStore(t)
			var lastIdx uint64

			// Create Partitions
			lastIdx++
			require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: queryPartition}))
			lastIdx++
			require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: queryPartition}))

			// Write the entry.
			if tc.write != nil {
				require.NoError(t, tc.write.Normalize())
				require.NoError(t, tc.write.Validate())

				lastIdx++
				require.NoError(t, s.EnsureConfigEntry(lastIdx, tc.write))
			}

			// Read the entries back.
			tx := s.db.ReadTxn()
			defer tx.Abort()

			entMeta := acl.NewEnterpriseMetaWithPartition(queryPartition, queryNamespace)
			idx, peers, err := peersForServiceTxn(tx, nil, queryName, &entMeta)
			require.NoError(t, err)

			// This is a little weird, but when there are no results, the index returned should be the max index for the
			// config entries table so that the caller can watch for changes to it
			if len(peers) == 0 {
				require.Equal(t, maxIndexTxn(tx, tableConfigEntries), idx)
			} else {
				require.Equal(t, lastIdx, idx)
			}

			// Verify the result.
			require.Len(t, peers, len(tc.expect))
			require.Equal(t, tc.expect, peers)
		})
	}
}

func TestStore_ReadDiscoveryChainConfigEntries_SamenessGroupAndPeers(t *testing.T) {
	s := testConfigStateStore(t)

	samenessGroup := &structs.SamenessGroupConfigEntry{
		Name: "group-1",
		Members: []structs.SamenessGroupMember{
			{Peer: "cluster-01"},
			{Peer: "cluster-02"},
			{Partition: "ap1"},
		},
	}

	entries := []structs.ConfigEntry{
		samenessGroup,
		&structs.ServiceResolverConfigEntry{
			Kind: structs.ServiceResolver,
			Name: "main",
			Failover: map[string]structs.ServiceResolverFailover{
				"*": {
					SamenessGroup: "group-1",
				},
			},
		},
	}

	for _, entry := range entries {
		require.NoError(t, s.EnsureConfigEntry(0, entry))
	}

	cluster01Peering := &pbpeering.Peering{
		ID:   testFooPeerID,
		Name: "cluster-01",
	}
	err := s.PeeringWrite(0, &pbpeering.PeeringWriteRequest{Peering: cluster01Peering})
	require.NoError(t, err)

	_, entrySet, err := s.readDiscoveryChainConfigEntries(nil, "main", nil, nil)
	require.NoError(t, err)

	require.Len(t, entrySet.Routers, 0)
	require.Len(t, entrySet.Splitters, 0)
	require.Len(t, entrySet.Resolvers, 1)
	require.Len(t, entrySet.Services, 0)
	prototest.AssertDeepEqual(t, entrySet.SamenessGroups, map[string]*structs.SamenessGroupConfigEntry{
		"group-1": samenessGroup,
	})
	prototest.AssertDeepEqual(t, entrySet.Peers, map[string]*pbpeering.Peering{
		"cluster-01": cluster01Peering,
		"cluster-02": nil,
	})
}

func TestStore_ReadDiscoveryChainConfigEntries_DefaultSamenessGroup(t *testing.T) {
	s := testConfigStateStore(t)

	require.NoError(t, s.PartitionWrite(0, &pbpartition.Partition{Name: "ap1"}))

	samenessGroup := &structs.SamenessGroupConfigEntry{
		Name:               "group-1",
		DefaultForFailover: true,
		IncludeLocal:       true,
		Members: []structs.SamenessGroupMember{
			{Peer: "cluster-01"},
			{Peer: "cluster-02"},
			{Partition: "ap1"},
		},
	}

	defaultServiceDefaults := &structs.ServiceConfigEntry{
		Name:     "main",
		Protocol: "http",
	}

	ap1ServiceDefaults := &structs.ServiceConfigEntry{
		Name:           "main",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", ""),
		Protocol:       "http",
	}

	ap1Resolver := &structs.ServiceResolverConfigEntry{
		Name:           "main",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", ""),
	}

	configEntries := []structs.ConfigEntry{
		defaultServiceDefaults,
		ap1ServiceDefaults,
		ap1Resolver,
		samenessGroup,
	}

	for _, e := range configEntries {
		require.NoError(t, s.EnsureConfigEntry(0, e))
	}

	cluster01Peering := &pbpeering.Peering{
		ID:   testFooPeerID,
		Name: "cluster-01",
	}
	err := s.PeeringWrite(0, &pbpeering.PeeringWriteRequest{Peering: cluster01Peering})
	require.NoError(t, err)

	_, entrySet, err := s.readDiscoveryChainConfigEntries(nil, "main", nil, nil)
	require.NoError(t, err)

	ap1SID := structs.NewServiceID("main", &acl.EnterpriseMeta{Partition: "ap1"})
	sid := structs.NewServiceID("main", nil)

	require.Len(t, entrySet.Routers, 0)
	require.Len(t, entrySet.Splitters, 0)
	prototest.AssertDeepEqual(t, entrySet.Resolvers, map[structs.ServiceID]*structs.ServiceResolverConfigEntry{
		ap1SID: ap1Resolver,
	})
	prototest.AssertDeepEqual(t, entrySet.Services, map[structs.ServiceID]*structs.ServiceConfigEntry{
		ap1SID: ap1ServiceDefaults,
		sid:    defaultServiceDefaults,
	})
	prototest.AssertDeepEqual(t, entrySet.DefaultSamenessGroup, samenessGroup)
	prototest.AssertDeepEqual(t, entrySet.Peers, map[string]*pbpeering.Peering{
		"cluster-01": cluster01Peering,
		"cluster-02": nil,
	})
}

// TestStore_MutualTLSMode_Validation_Ent checks that MutualTLSMode
// validates against the mesh config entry in the correct partition.
func TestStore_MutualTLSMode_Validation_Ent(t *testing.T) {
	meshDefault := &structs.MeshConfigEntry{
		// Disallow in the default partition.
		AllowEnablingPermissiveMutualTLS: false,
		EnterpriseMeta:                   acl.EnterpriseMeta{Partition: "default"},
	}
	meshPart1 := &structs.MeshConfigEntry{
		// Allow in "part1" partition.
		AllowEnablingPermissiveMutualTLS: true,
		EnterpriseMeta:                   acl.EnterpriseMeta{Partition: "part1"},
	}

	svcDefault := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "web",
		MutualTLSMode:  structs.MutualTLSModePermissive,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "default"},
	}

	svcNs1Part1 := &structs.ServiceConfigEntry{
		Kind:           structs.ServiceDefaults,
		Name:           "web",
		MutualTLSMode:  structs.MutualTLSModePermissive,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1", Namespace: "ns1"},
	}

	s := testConfigStateStore(t)

	var idx uint64
	var err error
	require.NoError(t, s.PartitionWrite(idx, &pbpartition.Partition{Name: "part1"}))
	idx++
	require.NoError(t, s.NamespaceWrite(idx, &pbnamespace.Namespace{Name: "ns1", Partition: "part1"}, false))
	idx++

	idx, err = writeConfigAndBumpIndexForTest(s, idx, meshDefault)
	require.NoError(t, err)
	idx, err = writeConfigAndBumpIndexForTest(s, idx, meshPart1)
	require.NoError(t, err)

	idx, err = writeConfigAndBumpIndexForTest(s, idx, svcDefault)
	require.Equal(t, permissiveModeNotAllowedError, err)
	_, err = writeConfigAndBumpIndexForTest(s, idx, svcNs1Part1)
	require.NoError(t, err)
}

func TestStore_ImportedServicesForPartition(t *testing.T) {
	s := NewStateStore(nil)

	// Setup partitions
	require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "upstream"}))
	require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "backend"}))
	require.NoError(t, s.PartitionWrite(3, &pbpartition.Partition{Name: "downstream"}))
	require.NoError(t, s.PartitionWrite(4, &pbpartition.Partition{Name: "other"}))

	// Setup namespaces
	require.NoError(t, s.NamespaceWrite(5, &pbnamespace.Namespace{Name: "apps", Partition: "upstream"}, false))
	require.NoError(t, s.NamespaceWrite(6, &pbnamespace.Namespace{Name: "data", Partition: "backend"}, false))

	// Setup exported-services config entries
	// 1. upstream partition exports to downstream
	upstreamExports := &structs.ExportedServicesConfigEntry{
		Name: "upstream",
		Services: []structs.ExportedService{
			{
				Name:      "payments",
				Namespace: "default",
				Consumers: []structs.ServiceConsumer{
					{Partition: "downstream"},
				},
			},
			{
				Name:      "api-gateway",
				Namespace: "apps",
				Consumers: []structs.ServiceConsumer{
					{Partition: "downstream"},
					{Peer: "east"}, // Should be filtered out
				},
			},
			{
				Name:      "internal-service",
				Namespace: "default",
				Consumers: []structs.ServiceConsumer{
					{Partition: "other"}, // Different target, should not appear
				},
			},
		},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("upstream"),
	}
	require.NoError(t, s.EnsureConfigEntry(7, upstreamExports))

	// 2. backend partition exports to downstream
	backendExports := &structs.ExportedServicesConfigEntry{
		Name: "backend",
		Services: []structs.ExportedService{
			{
				Name:      "database",
				Namespace: "data",
				Consumers: []structs.ServiceConsumer{
					{Partition: "downstream"},
				},
			},
			{
				Name:      "cache",
				Namespace: "default",
				Consumers: []structs.ServiceConsumer{
					{Partition: "downstream"},
				},
			},
		},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("backend"),
	}
	require.NoError(t, s.EnsureConfigEntry(8, backendExports))

	// 3. other partition exports to different partition (should NOT appear in downstream results)
	otherExports := &structs.ExportedServicesConfigEntry{
		Name: "other",
		Services: []structs.ExportedService{
			{
				Name:      "monitoring",
				Namespace: "default",
				Consumers: []structs.ServiceConsumer{
					{Partition: "upstream"}, // Different target
				},
			},
		},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("other"),
	}
	require.NoError(t, s.EnsureConfigEntry(9, otherExports))

	t.Run("downstream partition imports from multiple sources", func(t *testing.T) {
		ws := memdb.NewWatchSet()
		idx, imported, err := s.ImportedServicesForPartition(ws, "downstream")
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, imported, 4)

		// Convert to map for easier assertions
		importMap := make(map[string]*struct {
			Namespace       string
			SourcePartition string
		})
		for _, svc := range imported {
			key := svc.Service
			importMap[key] = &struct {
				Namespace       string
				SourcePartition string
			}{
				Namespace:       svc.Namespace,
				SourcePartition: svc.SourcePartition,
			}
		}

		// Verify each service
		require.Contains(t, importMap, "payments")
		require.Equal(t, "default", importMap["payments"].Namespace)
		require.Equal(t, "upstream", importMap["payments"].SourcePartition)

		require.Contains(t, importMap, "api-gateway")
		require.Equal(t, "apps", importMap["api-gateway"].Namespace)
		require.Equal(t, "upstream", importMap["api-gateway"].SourcePartition)

		require.Contains(t, importMap, "database")
		require.Equal(t, "data", importMap["database"].Namespace)
		require.Equal(t, "backend", importMap["database"].SourcePartition)

		require.Contains(t, importMap, "cache")
		require.Equal(t, "default", importMap["cache"].Namespace)
		require.Equal(t, "backend", importMap["cache"].SourcePartition)

		// Should NOT contain services exported to other partitions
		require.NotContains(t, importMap, "internal-service")
		require.NotContains(t, importMap, "monitoring")
	})

	t.Run("upstream partition imports from other", func(t *testing.T) {
		ws := memdb.NewWatchSet()
		idx, imported, err := s.ImportedServicesForPartition(ws, "upstream")
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, imported, 1)

		require.Equal(t, "monitoring", imported[0].Service)
		require.Equal(t, "default", imported[0].Namespace)
		require.Equal(t, "other", imported[0].SourcePartition)
	})

	t.Run("partition with no imports", func(t *testing.T) {
		ws := memdb.NewWatchSet()
		idx, imported, err := s.ImportedServicesForPartition(ws, "backend")
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Empty(t, imported)
	})

	t.Run("non-existent partition", func(t *testing.T) {
		ws := memdb.NewWatchSet()
		idx, imported, err := s.ImportedServicesForPartition(ws, "non-existent")
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Empty(t, imported)
	})

	t.Run("index updates on exported-services change", func(t *testing.T) {
		idx, imported, err := s.ImportedServicesForPartition(nil, "downstream")
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, imported, 4)

		// Update upstream exports to add a new service (keeping existing ones)
		updatedExports := &structs.ExportedServicesConfigEntry{
			Name: "upstream",
			Services: []structs.ExportedService{
				{
					Name:      "payments",
					Namespace: "default",
					Consumers: []structs.ServiceConsumer{
						{Partition: "downstream"},
					},
				},
				{
					Name:      "api-gateway",
					Namespace: "apps",
					Consumers: []structs.ServiceConsumer{
						{Partition: "downstream"},
						{Peer: "east"},
					},
				},
				{
					Name:      "new-service",
					Namespace: "default",
					Consumers: []structs.ServiceConsumer{
						{Partition: "downstream"},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("upstream"),
		}
		require.NoError(t, s.EnsureConfigEntry(10, updatedExports))

		// Query again and verify new service appears and index is updated
		idx, imported, err = s.ImportedServicesForPartition(nil, "downstream")
		require.NoError(t, err)
		require.Equal(t, uint64(10), idx)
		require.Len(t, imported, 5) // 3 from upstream + 2 from backend

		found := false
		for _, svc := range imported {
			if svc.Service == "new-service" {
				found = true
				require.Equal(t, "default", svc.Namespace)
				require.Equal(t, "upstream", svc.SourcePartition)
			}
		}
		require.True(t, found, "new-service should be in imported list")
	})

	t.Run("duplicate service from same partition is deduplicated", func(t *testing.T) {
		// Update upstream to export the same service twice (shouldn't happen in practice, but test it)
		duplicateExports := &structs.ExportedServicesConfigEntry{
			Name: "upstream",
			Services: []structs.ExportedService{
				{
					Name:      "duplicate-test",
					Namespace: "default",
					Consumers: []structs.ServiceConsumer{
						{Partition: "downstream"},
					},
				},
				{
					Name:      "duplicate-test",
					Namespace: "default",
					Consumers: []structs.ServiceConsumer{
						{Partition: "downstream"},
					},
				},
			},
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition("upstream"),
		}
		require.NoError(t, s.EnsureConfigEntry(11, duplicateExports))

		ws := memdb.NewWatchSet()
		idx, imported, err := s.ImportedServicesForPartition(ws, "downstream")
		require.NoError(t, err)
		require.Equal(t, uint64(11), idx)

		// Count occurrences of duplicate-test
		count := 0
		for _, svc := range imported {
			if svc.Service == "duplicate-test" {
				count++
			}
		}
		require.Equal(t, 1, count, "duplicate-test should appear only once")
	})

	t.Run("no exported services configured", func(t *testing.T) {
		// Create a fresh store with partitions but no exports
		s2 := NewStateStore(nil)
		require.NoError(t, s2.PartitionWrite(1, &pbpartition.Partition{Name: "p1"}))
		require.NoError(t, s2.PartitionWrite(2, &pbpartition.Partition{Name: "p2"}))

		ws := memdb.NewWatchSet()
		idx, imported, err := s2.ImportedServicesForPartition(ws, "p1")
		require.NoError(t, err)
		require.Equal(t, uint64(2), idx) // Index from partition writes
		require.Empty(t, imported)
	})
}
