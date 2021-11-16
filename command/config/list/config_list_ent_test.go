//go:build consulent
// +build consulent

package list

import (
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestConfigList_Enterprise(t *testing.T) {
	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	// Create a namespace.
	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create some config entries.
	_, _, err := client.ConfigEntries().Set(&api.ServiceConfigEntry{
		Kind:     api.ServiceDefaults,
		Name:     "web",
		Protocol: "tcp",
	}, nil)
	require.NoError(t, err)

	_, _, err = client.ConfigEntries().Set(&api.ServiceConfigEntry{
		Kind:     api.ServiceDefaults,
		Name:     "foo",
		Protocol: "tcp",
	}, nil)
	require.NoError(t, err)

	_, _, err = client.ConfigEntries().Set(&api.ServiceConfigEntry{
		Kind:     api.ServiceDefaults,
		Name:     "api",
		Protocol: "tcp",
	}, &api.WriteOptions{Namespace: "foo"})
	require.NoError(t, err)

	_, _, err = client.ConfigEntries().Set(&api.ServiceConfigEntry{
		Kind:     api.ServiceDefaults,
		Name:     "foo",
		Protocol: "tcp",
	}, &api.WriteOptions{Namespace: "foo"})
	require.NoError(t, err)

	// Get the entries in the default namespace.
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-kind=" + api.ServiceDefaults,
		}

		code := c.Run(args)
		require.Equal(t, 0, code)

		services := strings.Split(strings.Trim(ui.OutputWriter.String(), "\n"), "\n")

		require.ElementsMatch(t, []string{"web", "foo"}, services)
	}

	// Get the entries in the foo namespace.
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-namespace=foo",
			"-kind=" + api.ServiceDefaults,
		}

		code := c.Run(args)
		require.Equal(t, 0, code)

		services := strings.Split(strings.Trim(ui.OutputWriter.String(), "\n"), "\n")

		require.ElementsMatch(t, []string{"api", "foo"}, services)
	}
}
