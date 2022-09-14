//go:build consulent
// +build consulent

package establish

import (
	"context"
	"fmt"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testrpc"
)

func TestEstablishCommand_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	acceptor := agent.NewTestAgent(t, ``)
	t.Cleanup(func() { _ = acceptor.Shutdown() })

	dialer := agent.NewTestAgent(t, `datacenter = "dc2"`)
	t.Cleanup(func() { _ = dialer.Shutdown() })

	testrpc.WaitForTestAgent(t, acceptor.RPC, "dc1")
	testrpc.WaitForTestAgent(t, dialer.RPC, "dc2")

	acceptingClient := acceptor.Client()
	dialingClient := dialer.Client()

	_, _, err := dialingClient.Partitions().Create(context.Background(), &api.Partition{Name: "foo"}, &api.WriteOptions{})
	require.NoError(t, err, "could not create partition for test")

	t.Run("establish connection with partition", func(t *testing.T) {
		// Grab the token from the acceptor
		req := api.PeeringGenerateTokenRequest{PeerName: "baz"}
		res, _, err := acceptingClient.Peerings().GenerateToken(context.Background(), req, &api.WriteOptions{})
		require.NoError(t, err, "Could not generate peering token at acceptor")

		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + dialer.HTTPAddr(),
			"-name=bar",
			fmt.Sprintf("-peering-token=%s", res.PeeringToken),
			"-partition=foo",
		}

		code := cmd.Run(args)
		require.Equal(t, 0, code)
		output := ui.OutputWriter.String()
		require.Contains(t, output, "Success")

		peering, _, err := dialingClient.Peerings().Read(context.Background(), "bar", &api.QueryOptions{Partition: "foo"})
		require.NoError(t, err)
		require.Equal(t, "foo", peering.Partition)
	})
}
