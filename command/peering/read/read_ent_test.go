//go:build consulent
// +build consulent

package read

import (
	"context"
	"strings"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testrpc"
)

func TestReadCommand_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	acceptor := agent.NewTestAgent(t, ``)
	t.Cleanup(func() { _ = acceptor.Shutdown() })

	testrpc.WaitForTestAgent(t, acceptor.RPC, "dc1")

	acceptingClient := acceptor.Client()

	t.Run("read from partition with pretty print", func(t *testing.T) {

		generateReq := api.PeeringGenerateTokenRequest{
			PeerName:  "foo",
			Partition: "one",
			Meta: map[string]string{
				"env": "production",
			},
		}
		_, _, err := acceptingClient.Peerings().GenerateToken(context.Background(), generateReq, &api.WriteOptions{})
		require.NoError(t, err, "Could not generate peering token at acceptor for \"foo\"")

		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + acceptor.HTTPAddr(),
			"-name=foo",
			"-partition=one",
		}

		code := cmd.Run(args)
		require.Equal(t, 0, code)
		output := ui.OutputWriter.String()
		require.Greater(t, strings.Count(output, "\n"), 0) // Checking for some kind of empty output

		// Spot check some fields and values
		require.Contains(t, output, "foo")
		require.Contains(t, output, api.PeeringStatePending)
		require.Contains(t, output, "env=production")
		require.Contains(t, output, "Imported Services")
		require.Contains(t, output, "Exported Services")
	})
}
