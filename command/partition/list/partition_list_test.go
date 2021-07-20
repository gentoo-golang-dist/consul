// +build consulent

package list

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestAdminPartitionList_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestAdminPartitionList(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	_, _, err := client.Partitions().Create(context.Background(), &api.AdminPartition{
		Name: "foo",
	}, nil)

	require.NoError(t, err)

	_, _, err = client.Partitions().Create(context.Background(), &api.AdminPartition{
		Name:        "bar",
		Description: "test",
	}, nil)

	require.NoError(t, err)

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-format", "json",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	var partitions api.AdminPartitions
	bytes := ui.OutputWriter.Bytes()
	require.NoError(t, json.Unmarshal(bytes, &partitions.Partitions))
	// 2 + the default
	// TODO(partitions): fix List api call to check for 3 when added to initLeader
	require.Len(t, partitions.Partitions, 2)
}
