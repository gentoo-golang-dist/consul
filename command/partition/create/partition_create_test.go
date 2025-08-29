//go:build consulent

package create

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestPartitionCreate_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestPartitionCreate(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()

	client := a.Client()

	ui := cli.NewMockUi()
	c := New(ui)

	t.Run("gossip-enabled", func(t *testing.T) {
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-name", "foo",
			"-description", "foo",
		}

		code := c.Run(args)
		require.Empty(t, ui.ErrorWriter.String())
		require.Equal(t, 0, code)

		p, _, err := client.Partitions().Read(context.Background(), "foo", nil)
		require.NoError(t, err)
		require.NotNil(t, p)
		require.Equal(t, "foo", p.Description)
		require.False(t, p.DisableGossip)
	})

	t.Run("gossip-disabled", func(t *testing.T) {
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-name", "foo",
			"-description", "foo",
			"-disable-gossip",
		}

		code := c.Run(args)
		require.Empty(t, ui.ErrorWriter.String())
		require.Equal(t, 0, code)

		p, _, err := client.Partitions().Read(context.Background(), "foo", nil)
		require.NoError(t, err)
		require.NotNil(t, p)
		require.Equal(t, "foo", p.Description)
		require.True(t, p.DisableGossip)
	})
}
