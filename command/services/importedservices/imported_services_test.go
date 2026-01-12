// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package importedservices

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
)

func TestImportedServices_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestImportedServices_Error(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()

	t.Run("No imported services", func(t *testing.T) {
		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
		}

		code := cmd.Run(args)
		require.Equal(t, 0, code)

		output := ui.OutputWriter.String()
		require.Contains(t, output, "No imported services found")
	})

	t.Run("invalid format", func(t *testing.T) {
		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-format=toml",
		}

		code := cmd.Run(args)
		require.Equal(t, 1, code, "exited successfully when it should have failed")
		output := ui.ErrorWriter.String()
		require.Contains(t, output, "Invalid format")
	})
}

func TestImportedServices_Pretty(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// Create server (servers cannot be in partitions)
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	// Create downstream partition
	_, _, err := client.Partitions().Create(context.Background(), &api.Partition{Name: "downstream"}, nil)
	require.NoError(t, err)

	ui := cli.NewMockUi()
	c := New(ui)

	// Create upstream partition and export a service
	_, _, err = client.Partitions().Create(context.Background(), &api.Partition{Name: "upstream"}, nil)
	require.NoError(t, err)

	// Create exported-services config entry
	set, _, err := client.ConfigEntries().Set(&api.ExportedServicesConfigEntry{
		Name:      "upstream",
		Partition: "upstream",
		Services: []api.ExportedService{
			{
				Name:      "db",
				Namespace: "default",
				Consumers: []api.ServiceConsumer{
					{
						Partition: "downstream",
					},
				},
			},
			{
				Name:      "web",
				Namespace: "default",
				Consumers: []api.ServiceConsumer{
					{
						Partition: "downstream",
					},
				},
			},
		},
	}, nil)
	require.NoError(t, err)
	require.True(t, set)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition=downstream",
	}

	code := c.Run(args)
	require.Equal(t, 0, code)

	output := ui.OutputWriter.String()

	// Spot check some fields and values
	require.Contains(t, output, "db")
	require.Contains(t, output, "web")
	require.Contains(t, output, "upstream")
}

func TestImportedServices_JSON(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// Create server (servers cannot be in partitions)
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	// Create downstream partition
	_, _, err := client.Partitions().Create(context.Background(), &api.Partition{Name: "downstream"}, nil)
	require.NoError(t, err)

	ui := cli.NewMockUi()
	c := New(ui)

	// Create upstream partition and export a service
	_, _, err = client.Partitions().Create(context.Background(), &api.Partition{Name: "upstream"}, nil)
	require.NoError(t, err)

	// Create exported-services config entry
	set, _, err := client.ConfigEntries().Set(&api.ExportedServicesConfigEntry{
		Name:      "upstream",
		Partition: "upstream",
		Services: []api.ExportedService{
			{
				Name:      "db",
				Namespace: "default",
				Consumers: []api.ServiceConsumer{
					{
						Partition: "downstream",
					},
				},
			},
			{
				Name:      "web",
				Namespace: "default",
				Consumers: []api.ServiceConsumer{
					{
						Partition: "downstream",
					},
				},
			},
		},
	}, nil)
	require.NoError(t, err)
	require.True(t, set)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition=downstream",
		"-format=json",
	}

	code := c.Run(args)
	require.Equal(t, 0, code)

	output := ui.OutputWriter.String()

	var imported api.ImportedServicesResponse
	require.NoError(t, json.Unmarshal([]byte(output), &imported))

	require.Equal(t, "downstream", imported.Partition)
	require.Len(t, imported.ImportedServices, 2)

	// Check that we have both services
	serviceNames := make(map[string]bool)
	for _, svc := range imported.ImportedServices {
		serviceNames[svc.Service] = true
		require.Equal(t, "upstream", svc.SourcePartition)
		require.Equal(t, "default", svc.Namespace)
	}

	require.True(t, serviceNames["db"])
	require.True(t, serviceNames["web"])
}

func TestImportedServices_Filter(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// Create server (servers cannot be in partitions)
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	// Create downstream partition
	_, _, err := client.Partitions().Create(context.Background(), &api.Partition{Name: "downstream"}, nil)
	require.NoError(t, err)

	ui := cli.NewMockUi()
	c := New(ui)

	// Create upstream partition and export services
	_, _, err = client.Partitions().Create(context.Background(), &api.Partition{Name: "upstream"}, nil)
	require.NoError(t, err)

	set, _, err := client.ConfigEntries().Set(&api.ExportedServicesConfigEntry{
		Name:      "upstream",
		Partition: "upstream",
		Services: []api.ExportedService{
			{
				Name:      "db",
				Namespace: "default",
				Consumers: []api.ServiceConsumer{
					{
						Partition: "downstream",
					},
				},
			},
			{
				Name:      "web",
				Namespace: "default",
				Consumers: []api.ServiceConsumer{
					{
						Partition: "downstream",
					},
				},
			},
		},
	}, nil)
	require.NoError(t, err)
	require.True(t, set)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-partition=downstream",
		"-filter=Service == \"db\"",
	}

	code := c.Run(args)
	require.Equal(t, 0, code)

	output := ui.OutputWriter.String()

	// Should only contain db, not web
	require.Contains(t, output, "db")
	require.NotContains(t, output, "web")
}
