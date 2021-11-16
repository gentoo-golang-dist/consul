//go:build consulent
// +build consulent

package read

import (
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestConfigRead_Enterprise(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	// Create a namespace.
	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create some service entries.
	{
		_, _, err := client.ConfigEntries().Set(&api.ServiceConfigEntry{
			Kind:     api.ServiceDefaults,
			Name:     "web",
			Protocol: "udp",
		}, nil)
		require.NoError(t, err)
	}
	{
		_, _, err := client.ConfigEntries().Set(&api.ServiceConfigEntry{
			Kind:     api.ServiceDefaults,
			Name:     "web",
			Protocol: "tcp",
		}, &api.WriteOptions{Namespace: "foo"})
		require.NoError(t, err)
	}

	// Look up the entry in the default namespace.
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-kind=" + api.ServiceDefaults,
			"-name=web",
		}

		code := c.Run(args)
		require.Equal(t, 0, code)

		entry, err := api.DecodeConfigEntryFromJSON(ui.OutputWriter.Bytes())
		require.NoError(t, err)
		svc, ok := entry.(*api.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, api.ServiceDefaults, svc.Kind)
		require.Equal(t, "web", svc.Name)
		require.Equal(t, "udp", svc.Protocol)
	}

	// Look up the entry in the foo namespace.
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-kind=" + api.ServiceDefaults,
			"-namespace=foo",
			"-name=web",
		}

		code := c.Run(args)
		require.Equal(t, 0, code)

		entry, err := api.DecodeConfigEntryFromJSON(ui.OutputWriter.Bytes())
		require.NoError(t, err)
		svc, ok := entry.(*api.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, api.ServiceDefaults, svc.Kind)
		require.Equal(t, "web", svc.Name)
		require.Equal(t, "tcp", svc.Protocol)
	}
}
