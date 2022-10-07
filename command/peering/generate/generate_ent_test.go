//go:build consulent
// +build consulent

package generate

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testrpc"
)

func TestGenerateCommand_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	t.Cleanup(func() { _ = a.Shutdown() })
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	client := a.Client()

	_, _, err := client.Partitions().Create(context.Background(), &api.Partition{Name: "foo"}, &api.WriteOptions{})
	require.NoError(t, err, "could not create partition for test")

	t.Run("generate token with partition", func(t *testing.T) {
		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-name=bar",
			"-partition=foo",
		}

		code := cmd.Run(args)
		require.Equal(t, 0, code)
		token, err := base64.StdEncoding.DecodeString(ui.OutputWriter.String())
		require.NoError(t, err, "error decoding token")
		require.Contains(t, string(token), "\"ServerName\":\"server.dc1.peering.11111111-2222-3333-4444-555555555555.consul\"")

		peering, _, err := client.Peerings().Read(context.Background(), "bar", &api.QueryOptions{Partition: "foo"})
		require.NoError(t, err)
		require.Equal(t, "foo", peering.Partition)
	})
}
