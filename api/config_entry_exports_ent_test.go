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

	exports := &PartitionExportsConfigEntry{
		Name: "foo",
		Meta: map[string]string{
			"foo": "bar",
		},
	}

	_, wm, err := entries.Set(exports, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// get it
	entry, qm, err := entries.Get(PartitionExports, "foo", &QueryOptions{Partition: "foo"})
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)

	// verify it
	readExports, ok := entry.(*PartitionExportsConfigEntry)
	require.True(t, ok)
	require.Equal(t, exports.Name, readExports.Name)
	require.Equal(t, exports.Meta, readExports.Meta)
	require.Equal(t, exports.Meta, readExports.GetMeta())

	// update it
	exportsUpdated := &PartitionExportsConfigEntry{
		Name: "foo",
		Services: []ExportedService{
			{
				Name: "web",
				Consumers: []ServiceConsumer{
					{
						Partition: "bar",
					},
				},
			},
		},
		Meta: map[string]string{
			"foo": "1",
		},
	}
	_, wm, err = entries.Set(exportsUpdated, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// get it
	entry, qm, err = entries.Get(PartitionExports, "foo", &QueryOptions{Partition: "foo"})
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)

	// verify it
	readExports, ok = entry.(*PartitionExportsConfigEntry)
	require.True(t, ok)
	require.Equal(t, exportsUpdated.Name, readExports.Name)
	require.Equal(t, exportsUpdated.Meta, readExports.Meta)
	require.Equal(t, exportsUpdated.Meta, readExports.GetMeta())
	require.Equal(t, exportsUpdated.GetPartition(), readExports.GetPartition())

	// delete it
	wm, err = entries.Delete(PartitionExports, "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// verify deletion
	_, _, err = entries.Get(PartitionExports, "foo", nil)
	require.Error(t, err)
}
