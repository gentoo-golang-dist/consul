// +build consulent

package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPI_ConfigEntries_PartitionExports(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ap := c.Partitions()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, _, err := ap.Create(ctx, &AdminPartition{Name: "foo"}, nil)
	require.NoError(t, err)

	entries := c.ConfigEntries()

	runStep(t, "set and get", func(t *testing.T) {
		exports := &PartitionExportsConfigEntry{
			Name: defaultPartition,
			Services: []ExportedService{
				{
					Name:      "db",
					Namespace: defaultNamespace,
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
			Partition: defaultPartition,
		}

		_, wm, err := entries.Set(exports, nil)
		require.NoError(t, err)
		require.NotNil(t, wm)
		require.NotEqual(t, 0, wm.RequestTime)

		entry, qm, err := entries.Get(PartitionExports, defaultPartition, nil)
		require.NoError(t, err)
		require.NotNil(t, qm)
		require.NotEqual(t, 0, qm.RequestTime)

		result, ok := entry.(*PartitionExportsConfigEntry)
		require.True(t, ok)

		// ignore indexes
		result.CreateIndex = 0
		result.ModifyIndex = 0
		require.Equal(t, exports, result)
	})

	runStep(t, "update", func(t *testing.T) {
		updated := &PartitionExportsConfigEntry{
			Name: defaultPartition,
			Services: []ExportedService{
				{
					Name:      "db",
					Namespace: defaultNamespace,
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
			Partition: defaultPartition,
		}

		_, wm, err := entries.Set(updated, nil)
		require.NoError(t, err)
		require.NotNil(t, wm)
		require.NotEqual(t, 0, wm.RequestTime)

		entry, qm, err := entries.Get(PartitionExports, defaultPartition, nil)
		require.NoError(t, err)
		require.NotNil(t, qm)
		require.NotEqual(t, 0, qm.RequestTime)

		result, ok := entry.(*PartitionExportsConfigEntry)
		require.True(t, ok)

		// ignore indexes
		result.CreateIndex = 0
		result.ModifyIndex = 0
		require.Equal(t, updated, result)
	})

	runStep(t, "list", func(t *testing.T) {
		entries, qm, err := entries.List(PartitionExports, nil)
		require.NoError(t, err)
		require.NotNil(t, qm)
		require.NotEqual(t, 0, qm.RequestTime)
		require.Len(t, entries, 1)
	})

	runStep(t, "delete", func(t *testing.T) {
		wm, err := entries.Delete(PartitionExports, defaultPartition, nil)
		require.NoError(t, err)
		require.NotNil(t, wm)
		require.NotEqual(t, 0, wm.RequestTime)

		// verify deletion
		_, _, err = entries.Get(MeshConfig, defaultPartition, nil)
		require.Error(t, err)
	})
}
