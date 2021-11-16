//go:build consulent
// +build consulent

package read

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestAdminPartitionRead_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestAdminPartitionRead(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	_, _, err := client.Partitions().Create(context.Background(), &api.AdminPartition{
		Name: "foo",
	}, nil)

	require.NoError(t, err)

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-format", "json",
		"foo",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	var ns api.AdminPartition
	require.NoError(t, json.Unmarshal(ui.OutputWriter.Bytes(), &ns))
	require.Equal(t, "foo", ns.Name)

	args = []string{
		"-http-addr=" + a.HTTPAddr(),
		"doesnt-exist",
	}

	code = c.Run(args)
	require.Equal(t, 1, code)
	require.Equal(t, "admin partition \"doesnt-exist\" does not exist\n", ui.ErrorWriter.String())
}
