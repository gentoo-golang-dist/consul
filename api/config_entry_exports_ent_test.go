// +build consulent

package api

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPI_ConfigEntries_ServiceExports(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	config_entries := c.ConfigEntries()

	exports := &ServiceExportsConfigEntry{
		Partition: "foo",
		Meta: map[string]string{
			"foo": "bar",
		},
	}

	_, wm, err := config_entries.Set(exports, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// get it
	entry, qm, err := config_entries.Get(ServiceExports, "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)

	// verify it
	readExports, ok := entry.(*ServiceExportsConfigEntry)
	require.True(t, ok)
	require.Equal(t, exports.Partition, readExports.Partition)
	require.Equal(t, exports.Meta, readExports.Meta)
	require.Equal(t, exports.Meta, readExports.GetMeta())

	// update it
	exportsUpdated := &ServiceExportsConfigEntry{
		Partition: "foo",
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
	_, wm, err = config_entries.Set(exportsUpdated, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// get it
	entry, qm, err = config_entries.Get(ServiceExports, "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)

	// verify it
	readExports, ok = entry.(*ServiceExportsConfigEntry)
	require.True(t, ok)
	require.Equal(t, exportsUpdated.Partition, readExports.Partition)
	require.Equal(t, exportsUpdated.Meta, readExports.Meta)
	require.Equal(t, exportsUpdated.Meta, readExports.GetMeta())

	// delete it
	wm, err = config_entries.Delete(ServiceExports, "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// verify deletion
	_, _, err = config_entries.Get(ServiceExports, "foo", nil)
	require.Error(t, err)
}
