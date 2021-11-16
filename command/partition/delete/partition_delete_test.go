//go:build consulent
// +build consulent

package delete

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestAdminPartitionDelete_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestAdminPartitionDelete(t *testing.T) {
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
		"foo",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	// ensure the admin partition was marked for deletion or has already been deleted
	ns, _, err := client.Partitions().Read(context.Background(), "foo", nil)
	if err != nil {
		require.Contains(t, err.Error(), "Unexpected response code: 404")
		require.Nil(t, ns)
	} else {
		require.NotNil(t, ns)
		require.NotNil(t, ns.DeletedAt)
		require.False(t, ns.DeletedAt.IsZero())
	}
}
