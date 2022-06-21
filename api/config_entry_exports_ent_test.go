//go:build consulent
// +build consulent

package api

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
)

func TestAPI_ConfigEntries_ExportedServices_Enterprise(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, _, err := ap.Create(ctx, &Partition{Name: "foo"}, nil)
	require.NoError(t, err)

	entries := c.ConfigEntries()

	testutil.RunStep(t, "set and get", func(t *testing.T) {
		exports := &ExportedServicesConfigEntry{
			Name: splitDefaultPartition,
			Meta: map[string]string{
				"gir": "zim",
			},
			Partition: splitDefaultPartition,
		}

		_, wm, err := entries.Set(exports, nil)
		require.NoError(t, err)
		require.NotNil(t, wm)
		require.NotEqual(t, 0, wm.RequestTime)

		entry, qm, err := entries.Get(ExportedServices, splitDefaultPartition, nil)
		require.NoError(t, err)
		require.NotNil(t, qm)
		require.NotEqual(t, 0, qm.RequestTime)

		result, ok := entry.(*ExportedServicesConfigEntry)
		require.True(t, ok)

		// ignore indexes
		result.CreateIndex = 0
		result.ModifyIndex = 0
		require.Equal(t, exports, result)
	})

	testutil.RunStep(t, "update", func(t *testing.T) {
		updated := &ExportedServicesConfigEntry{
			Name: splitDefaultPartition,
			Services: []ExportedService{
				{
					Name:      "db",
					Namespace: splitDefaultNamespace,
					Consumers: []ServiceConsumer{
						{
							Partition: "alpha",
						},
					},
				},
			},
			Meta: map[string]string{
				"foo": "bar",
				"gir": "zim",
			},
			Partition: splitDefaultPartition,
		}

		_, wm, err := entries.Set(updated, nil)
		require.NoError(t, err)
		require.NotNil(t, wm)
		require.NotEqual(t, 0, wm.RequestTime)

		entry, qm, err := entries.Get(ExportedServices, splitDefaultPartition, nil)
		require.NoError(t, err)
		require.NotNil(t, qm)
		require.NotEqual(t, 0, qm.RequestTime)

		result, ok := entry.(*ExportedServicesConfigEntry)
		require.True(t, ok)

		// ignore indexes
		result.CreateIndex = 0
		result.ModifyIndex = 0
		require.Equal(t, updated, result)
	})

	testutil.RunStep(t, "list", func(t *testing.T) {
		entries, qm, err := entries.List(ExportedServices, nil)
		require.NoError(t, err)
		require.NotNil(t, qm)
		require.NotEqual(t, 0, qm.RequestTime)
		require.Len(t, entries, 1)
	})

	testutil.RunStep(t, "delete", func(t *testing.T) {
		wm, err := entries.Delete(ExportedServices, splitDefaultPartition, nil)
		require.NoError(t, err)
		require.NotNil(t, wm)
		require.NotEqual(t, 0, wm.RequestTime)

		// verify deletion
		_, _, err = entries.Get(MeshConfig, splitDefaultPartition, nil)
		require.Error(t, err)
	})
}
