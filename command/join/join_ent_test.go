//go:build consulent
// +build consulent

package join

import (
	"context"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

func TestJoinCommandJoin_LAN_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a1 := agent.NewTestAgent(t, ``)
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

	t.Run("have client join incorrect partition", func(t *testing.T) {
		t.Run("default", func(t *testing.T) {
			ui := cli.NewMockUi()
			cmd := New(ui)
			args := []string{
				"-http-addr=" + a2.HTTPAddr(),
				"-partition=default",
				a1.Config.SerfBindAddrLAN.String(),
			}

			require.Equal(t, 1, cmd.Run(args), ui.ErrorWriter.String())
			require.Contains(t, ui.ErrorWriter.String(),
				`Unexpected response code: 500 (target partition "default" must match client agent partition "foo")`)
		})
		t.Run("non-default", func(t *testing.T) {
			ui := cli.NewMockUi()
			cmd := New(ui)
			args := []string{
				"-http-addr=" + a2.HTTPAddr(),
				"-partition=bar",
				a1.Config.SerfBindAddrLAN.String(),
			}

			require.Equal(t, 1, cmd.Run(args), ui.ErrorWriter.String())
			require.Contains(t, ui.ErrorWriter.String(),
				`Unexpected response code: 500 (target partition "bar" must match client agent partition "foo")`)
		})
	})

	t.Run("actually do it properly", func(t *testing.T) {
		ui := cli.NewMockUi()
		cmd := New(ui)
		args := []string{
			"-http-addr=" + a2.HTTPAddr(),
			"-partition=foo",
			a1.Config.SerfBindAddrLAN.String(),
		}

		require.Equal(t, 0, cmd.Run(args), ui.ErrorWriter.String())

		t.Run("check the server", func(t *testing.T) {
			retry.Run(t, func(r *retry.R) {
				m, err := a1.LANMembers(consul.LANMemberFilter{Partition: "foo"})
				require.NoError(r, err)
				require.Len(r, m, 2)
			})
		})
		t.Run("check the client", func(t *testing.T) {
			retry.Run(t, func(r *retry.R) {
				require.Len(r, a2.LANMembersInAgentPartition(), 2)
			})
		})
	})
}
