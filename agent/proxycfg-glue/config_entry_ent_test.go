//go:build consulent
// +build consulent

package proxycfgglue

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbconfigentry"
	"github.com/hashicorp/consul/proto/private/pbsubscribe"
)

func TestConfigEntryListView_Enterprise(t *testing.T) {
	const index uint64 = 123

	events := []*pbsubscribe.Event{
		{
			Index: index,
			Payload: &pbsubscribe.Event_ConfigEntry{
				ConfigEntry: &pbsubscribe.ConfigEntryUpdate{
					Op: pbsubscribe.ConfigEntryUpdate_Upsert,
					ConfigEntry: &pbconfigentry.ConfigEntry{
						Kind: pbconfigentry.Kind_KindServiceResolver,
						Name: "service",
						EnterpriseMeta: &pbcommon.EnterpriseMeta{
							Partition: "partition-a",
							Namespace: "namespace-a",
						},
						Entry: &pbconfigentry.ConfigEntry_ServiceResolver{
							ServiceResolver: &pbconfigentry.ServiceResolver{},
						},
					},
				},
			},
		},
		{
			Index: index,
			Payload: &pbsubscribe.Event_ConfigEntry{
				ConfigEntry: &pbsubscribe.ConfigEntryUpdate{
					Op: pbsubscribe.ConfigEntryUpdate_Upsert,
					ConfigEntry: &pbconfigentry.ConfigEntry{
						Kind: pbconfigentry.Kind_KindServiceResolver,
						Name: "service",
						EnterpriseMeta: &pbcommon.EnterpriseMeta{
							Partition: "partition-a",
							Namespace: "namespace-b",
						},
						Entry: &pbconfigentry.ConfigEntry_ServiceResolver{
							ServiceResolver: &pbconfigentry.ServiceResolver{},
						},
					},
				},
			},
		},
		{
			Index: index,
			Payload: &pbsubscribe.Event_ConfigEntry{
				ConfigEntry: &pbsubscribe.ConfigEntryUpdate{
					Op: pbsubscribe.ConfigEntryUpdate_Upsert,
					ConfigEntry: &pbconfigentry.ConfigEntry{
						Kind: pbconfigentry.Kind_KindServiceResolver,
						Name: "service",
						EnterpriseMeta: &pbcommon.EnterpriseMeta{
							Partition: "partition-b",
							Namespace: "namespace-a",
						},
						Entry: &pbconfigentry.ConfigEntry_ServiceResolver{
							ServiceResolver: &pbconfigentry.ServiceResolver{},
						},
					},
				},
			},
		},
	}

	t.Run("wildcard", func(t *testing.T) {
		view := newConfigEntryListView(structs.ServiceResolver, *structs.WildcardEnterpriseMetaInPartition(structs.WildcardSpecifier))
		require.NoError(t, view.Update(events))

		result := view.Result(index)
		resp, ok := result.(*structs.IndexedConfigEntries)
		require.Truef(t, ok, "expected IndexedConfigEntries, got: %T", result)
		require.Len(t, resp.Entries, 3)
	})

	t.Run("partition filter", func(t *testing.T) {
		view := newConfigEntryListView(structs.ServiceResolver, *structs.WildcardEnterpriseMetaInPartition("partition-a"))
		require.NoError(t, view.Update(events))

		result := view.Result(index)
		resp, ok := result.(*structs.IndexedConfigEntries)
		require.Truef(t, ok, "expected IndexedConfigEntries, got: %T", result)
		require.Len(t, resp.Entries, 2)
	})

	t.Run("namespace filter", func(t *testing.T) {
		view := newConfigEntryListView(structs.ServiceResolver, acl.EnterpriseMeta{Partition: structs.WildcardSpecifier, Namespace: "namespace-a"})
		require.NoError(t, view.Update(events))

		result := view.Result(index)
		resp, ok := result.(*structs.IndexedConfigEntries)
		require.Truef(t, ok, "expected IndexedConfigEntries, got: %T", result)
		require.Len(t, resp.Entries, 2)
	})

	t.Run("partition + namespace filter", func(t *testing.T) {
		view := newConfigEntryListView(structs.ServiceResolver, acl.EnterpriseMeta{Partition: "partition-a", Namespace: "namespace-a"})
		require.NoError(t, view.Update(events))

		result := view.Result(index)
		resp, ok := result.(*structs.IndexedConfigEntries)
		require.Truef(t, ok, "expected IndexedConfigEntries, got: %T", result)
		require.Len(t, resp.Entries, 1)
	})
}
