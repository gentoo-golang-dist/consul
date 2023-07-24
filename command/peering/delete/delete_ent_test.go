//go:build consulent
// +build consulent

package delete

import (
	"context"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testrpc"
)

func TestDeleteCommand_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	acceptor := agent.NewTestAgent(t, ``)
	t.Cleanup(func() { _ = acceptor.Shutdown() })

	testrpc.WaitForTestAgent(t, acceptor.RPC, "dc1")

	acceptingClient := acceptor.Client()

	t.Run("delete connection with partition", func(t *testing.T) {

		req := api.PeeringGenerateTokenRequest{PeerName: "foo", Partition: "bar"}
		_, _, err := acceptingClient.Peerings().GenerateToken(context.Background(), req, &api.WriteOptions{})
		require.NoError(t, err, "Could not generate peering token at acceptor")

		req = api.PeeringGenerateTokenRequest{PeerName: "foo", Partition: "baz"}
		_, _, err = acceptingClient.Peerings().GenerateToken(context.Background(), req, &api.WriteOptions{})
		require.NoError(t, err, "Could not generate peering token at acceptor")

		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + acceptor.HTTPAddr(),
			"-name=foo",
			"-partition=bar",
		}

		code := cmd.Run(args)
		require.Equal(t, 0, code)
		output := ui.OutputWriter.String()
		require.Contains(t, output, "Success")

		peering, _, err := acceptingClient.Peerings().Read(context.Background(), "foo", &api.QueryOptions{Partition: "baz"})
		require.NoError(t, err, "missing peering in the alternate namespace")
		require.NotNil(t, peering)
		require.Equal(t, "foo", peering.Name)
		require.Nil(t, peering.DeletedAt)
	})
}
