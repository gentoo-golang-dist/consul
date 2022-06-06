//go:build consulent
// +build consulent

package create

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/api"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
)

func TestNamespaceCreate_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestNamespaceCreate(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()

	client := a.Client()

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-description", "foo",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	ns, _, err := client.Namespaces().Read("foo", nil)
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, "foo", ns.Description)
	require.Empty(t, ns.Partition)
}

func TestNamespaceCreatePartitionDoNotExist(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-description", "foo",
		"-partition", "bar",
	}

	code := c.Run(args)
	require.Contains(t, ui.ErrorWriter.String(), "Partition \"bar\" does not exist")
	require.Equal(t, 1, code)
}

func TestNamespaceCreatePartition(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()

	client := a.Client()

	ui := cli.NewMockUi()
	c := New(ui)

	_, _, err := client.Partitions().Create(context.Background(), &api.Partition{
		Name: "bar",
	}, nil)
	require.NoError(t, err)
	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-description", "foo",
		"-partition", "bar",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	ns, _, err := client.Namespaces().Read("foo", &api.QueryOptions{Partition: "bar"})
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, "foo", ns.Description)
	require.Equal(t, "bar", ns.Partition)
}
