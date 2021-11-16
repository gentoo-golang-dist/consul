//go:build consulent
// +build consulent

package delete

import (
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestConfigDelete_Enterprise(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	// Create a namespace.
	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create a service entry in both the default and foo namespaces.
	_, _, err := client.ConfigEntries().Set(&api.ServiceConfigEntry{
		Kind:     api.ServiceDefaults,
		Name:     "web",
		Protocol: "udp",
	}, nil)
	require.NoError(t, err)

	_, _, err = client.ConfigEntries().Set(&api.ServiceConfigEntry{
		Kind:     api.ServiceDefaults,
		Name:     "web",
		Protocol: "tcp",
	}, &api.WriteOptions{Namespace: "foo"})
	require.NoError(t, err)

	// Delete the entry from the foo namespace.
	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-kind=" + api.ServiceDefaults,
		"-namespace=foo",
		"-name=web",
	}

	ui := cli.NewMockUi()
	c := New(ui)
	code := c.Run(args)
	require.Equal(t, 0, code)
	require.Contains(t, ui.OutputWriter.String(),
		"Config entry deleted: service-defaults/web")
	require.Empty(t, ui.ErrorWriter.String())

	// Make sure it's gone.
	{
		entry, _, err := client.ConfigEntries().Get(api.ServiceDefaults, "web", &api.QueryOptions{Namespace: "foo"})
		require.Error(t, err)
		require.Nil(t, entry)
	}
	// Make sure it still exists in the default namespace.
	{
		entry, _, err := client.ConfigEntries().Get(api.ServiceDefaults, "web", nil)
		require.NoError(t, err)
		require.NotNil(t, entry)
	}
}
