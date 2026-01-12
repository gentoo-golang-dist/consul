// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent

package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPI_ImportedServices_Enterprise(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ctx := context.Background()

	// Create partitions
	partition1 := Partition{Name: "upstream"}
	_, _, err := c.Partitions().Create(ctx, &partition1, nil)
	require.NoError(t, err)

	partition2 := Partition{Name: "downstream"}
	_, _, err = c.Partitions().Create(ctx, &partition2, nil)
	require.NoError(t, err)

	// Create exported-services config entry in upstream partition
	entry := &ExportedServicesConfigEntry{
		Name:      "upstream",
		Partition: "upstream",
		Services: []ExportedService{
			{
				Name:      "web",
				Namespace: "default",
				Consumers: []ServiceConsumer{
					{Partition: "downstream"},
				},
			},
			{
				Name:      "api",
				Namespace: "default",
				Consumers: []ServiceConsumer{
					{Partition: "downstream"},
				},
			},
		},
	}

	_, _, err = c.ConfigEntries().Set(entry, nil)
	require.NoError(t, err)

	// Query imported services for downstream partition
	resp, meta, err := c.ImportedServices(&QueryOptions{
		Partition: "downstream",
	})
	require.NoError(t, err)
	require.NotNil(t, meta)
	require.NotNil(t, resp)
	require.Equal(t, "downstream", resp.Partition)
	require.Len(t, resp.ImportedServices, 2)

	// Verify the services
	expected := []ImportedService{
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
	require.ElementsMatch(t, expected, resp.ImportedServices)

	// Query partition with no imports
	resp, meta, err = c.ImportedServices(&QueryOptions{
		Partition: "upstream",
	})
	require.NoError(t, err)
	require.NotNil(t, meta)
	require.NotNil(t, resp)
	require.Equal(t, "upstream", resp.Partition)
	require.Empty(t, resp.ImportedServices)
}
