//go:build consulent
// +build consulent

package members

import (
	"context"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
)

func TestPartition_Members(t *testing.T) {
	t.Parallel()

	a1 := agent.NewTestAgent(t, `
		bootstrap = true
		server = true
		performance {
			raft_multiplier = 1
		}`)
	defer a1.Shutdown()
	client := a1.Client()

	// Create two partitions
	for _, name := range []string{"foo", "bar"} {
		_, _, err := client.Partitions().Create(context.Background(), &api.AdminPartition{Name: name}, nil)
		require.NoError(t, err)
	}

	t.Run("Not specifying a partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
		}

		require.Equal(t, 0, c.Run(args), ui.ErrorWriter.String())

		out := decodeOutput(t, ui.OutputWriter.String())
		require.Len(t, out, 1)
		line := out[0]
		require.Equal(t, a1.Config.NodeName, line["Node"])
		require.Equal(t, "default", line["Partition"])
		require.Equal(t, "<all>", line["Segment"])
	})

	t.Run("Specify a partition that exists", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-partition=foo",
		}

		require.Equal(t, 0, c.Run(args), ui.ErrorWriter.String())

		// Servers are in all partitions
		out := decodeOutput(t, ui.OutputWriter.String())
		require.Len(t, out, 1)
		line := out[0]
		require.Equal(t, a1.Config.NodeName, line["Node"])
		require.Equal(t, "default", line["Partition"])
		require.Equal(t, "<all>", line["Segment"])
	})

	t.Run("Specify a partition that doesn't exist", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-status=a.*e",
			"-partition=nope",
		}

		require.Equal(t, 1, c.Run(args), ui.ErrorWriter.String())

		require.Contains(t, ui.ErrorWriter.String(), `Error retrieving members: Unexpected response code: 500 (partition "nope" not found)`)
	})

	// Start a second agent joining as a client in a partition
	a2 := agent.NewTestAgent(t, `
		server = false
		bootstrap = false
		partition = "foo"`)
	defer a2.Shutdown()

	_, err := a2.JoinLAN([]string{a1.Config.SerfBindAddrLAN.String()}, a2.AgentEnterpriseMeta())
	require.NoError(t, err)

	t.Run("Should see the client agent when passing the partition from the server", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			// "-status=a.*e",
			"-partition=foo",
		}

		require.Equal(t, 0, c.Run(args), ui.ErrorWriter.String())

		// Servers are in all partitions
		out := decodeOutput(t, ui.OutputWriter.String())
		require.Len(t, out, 2)
		{ // servers go first
			line := out[0]
			require.Equal(t, a1.Config.NodeName, line["Node"])
			require.Equal(t, "default", line["Partition"])
			require.Equal(t, "<all>", line["Segment"])
		}
		{ // followed by clients
			line := out[1]
			require.Equal(t, a2.Config.NodeName, line["Node"])
			require.Equal(t, "foo", line["Partition"])
			require.Equal(t, "", line["Segment"])
		}

	})

	t.Run("Should see the client agent when passing the partition from the client", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a2.HTTPAddr(),
			// "-status=a.*e",
			"-partition=foo",
		}

		require.Equal(t, 0, c.Run(args), ui.ErrorWriter.String())

		// Servers are in all partitions
		out := decodeOutput(t, ui.OutputWriter.String())
		require.Len(t, out, 2)
		{ // servers go first
			line := out[0]
			require.Equal(t, a1.Config.NodeName, line["Node"])
			require.Equal(t, "default", line["Partition"])
			require.Equal(t, "<all>", line["Segment"])
		}
		{ // followed by clients
			line := out[1]
			require.Equal(t, a2.Config.NodeName, line["Node"])
			require.Equal(t, "foo", line["Partition"])
			require.Equal(t, "", line["Segment"])
		}
	})

	t.Run("Should not see the client agent when passing different partition from the server", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-status=a.*e",
			"-partition=bar",
		}

		require.Equal(t, 0, c.Run(args), ui.ErrorWriter.String())

		// Servers are in all partitions
		out := decodeOutput(t, ui.OutputWriter.String())
		require.Len(t, out, 1)
		{ // servers go first
			line := out[0]
			require.Equal(t, a1.Config.NodeName, line["Node"])
			require.Equal(t, "default", line["Partition"])
			require.Equal(t, "<all>", line["Segment"])
		}
	})

	t.Run("Should not see the client agent when passing different partition from the client", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a2.HTTPAddr(),
			"-status=a.*e",
			"-partition=bar",
		}

		require.Equal(t, 1, c.Run(args), ui.ErrorWriter.String())

		require.Contains(t, ui.ErrorWriter.String(), `Error retrieving members: Unexpected response code: 500 (partition "bar" not found)`)
	})
}
