//go:build consulent
// +build consulent

package forceleave

import (
	"context"
	"testing"

	"github.com/hashicorp/serf/serf"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

func TestForceLeaveCommand_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a1 := agent.NewTestAgent(t, `
		bootstrap = true
		server = true
	`)
	defer a1.Shutdown()
	client := a1.Client()

	// Create two partitions
	for _, name := range []string{"foo", "bar"} {
		_, _, err := client.Partitions().Create(context.Background(), &api.AdminPartition{Name: name}, nil)
		require.NoError(t, err)
	}

	// Wait for the partitioned gossip pools to be ready.
	retry.Run(t, func(r *retry.R) {
		partitions, err := a1.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, partitions, 3)
	})

	// Start a second agent joining as a client in a partition
	a2 := agent.NewTestAgent(t, `
		server = false
		bootstrap = false
		partition = "foo"`)
	defer a2.Shutdown()

	_, err := a2.JoinLAN([]string{a1.Config.SerfBindAddrLAN.String()}, a2.AgentEnterpriseMeta())
	require.NoError(t, err)

	// Forcibly shutdown a2 so that it appears "failed" in a1
	require.NoError(t, a2.Shutdown())

	t.Run("try force leaving it without specifying the partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			a2.Config.NodeName,
		}

		require.Equal(t, 1, c.Run(args), ui.ErrorWriter.String())
		require.Contains(t, ui.ErrorWriter.String(),
			`Error force leaving: Unexpected response code: 500 (agent: No node found with name`)
	})

	t.Run("try force leaving it and specifying the wrong partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-partition=bar",
			a2.Config.NodeName,
		}

		require.Equal(t, 1, c.Run(args), ui.ErrorWriter.String())
		require.Contains(t, ui.ErrorWriter.String(),
			`Error force leaving: Unexpected response code: 500 (agent: No node found with name`)
	})

	t.Run("try force leaving it and specifying the right partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-partition=foo",
			a2.Config.NodeName,
		}

		require.Equal(t, 0, c.Run(args), ui.ErrorWriter.String())

		retry.Run(t, func(r *retry.R) {
			m, err := a1.LANMembers(consul.LANMemberFilter{Partition: "foo"})
			require.NoError(r, err)
			require.Len(r, m, 2)

			var found *serf.Member
			for _, member := range m {
				if member.Name == a2.Config.NodeName {
					found = &member
				}
			}
			require.NotNil(r, found)
			require.Equal(r, serf.StatusLeft, found.Status)
		})
	})
}

func TestForceLeaveCommand_prune_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a1 := agent.NewTestAgent(t, `
		bootstrap = true
		server = true
	`)
	defer a1.Shutdown()
	client := a1.Client()

	// Create two partitions
	for _, name := range []string{"foo", "bar"} {
		_, _, err := client.Partitions().Create(context.Background(), &api.AdminPartition{Name: name}, nil)
		require.NoError(t, err)
	}

	// Wait for the partitioned gossip pools to be ready.
	retry.Run(t, func(r *retry.R) {
		partitions, err := a1.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, partitions, 3)
	})

	// Start a second agent joining as a client in a partition
	a2 := agent.NewTestAgent(t, `
		server = false
		bootstrap = false
		partition = "foo"`)
	defer a2.Shutdown()

	_, err := a2.JoinLAN([]string{a1.Config.SerfBindAddrLAN.String()}, a2.AgentEnterpriseMeta())
	require.NoError(t, err)

	// Forcibly shutdown a2 so that it appears "failed" in a1
	require.NoError(t, a2.Shutdown())

	t.Run("try force leaving it without specifying the partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-prune",
			a2.Config.NodeName,
		}

		require.Equal(t, 1, c.Run(args), ui.ErrorWriter.String())
		require.Contains(t, ui.ErrorWriter.String(),
			`Error force leaving: Unexpected response code: 500 (agent: No node found with name`)
	})

	t.Run("try force leaving it and specifying the wrong partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-prune",
			"-partition=bar",
			a2.Config.NodeName,
		}

		require.Equal(t, 1, c.Run(args), ui.ErrorWriter.String())
		require.Contains(t, ui.ErrorWriter.String(),
			`Error force leaving: Unexpected response code: 500 (agent: No node found with name`)
	})

	t.Run("try force leaving it and specifying the right partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-prune",
			"-partition=foo",
			a2.Config.NodeName,
		}

		require.Equal(t, 0, c.Run(args), ui.ErrorWriter.String())

		retry.Run(t, func(r *retry.R) {
			m, err := a1.LANMembers(consul.LANMemberFilter{Partition: "foo"})
			require.NoError(r, err)
			require.Len(r, m, 1)
		})
	})
}
