//go:build consulent
// +build consulent

package update

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestPartitionUpdate_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestPartitionUpdateWithACL(t *testing.T) {
	t.Parallel()
	a := agent.NewTestAgent(t, agent.TestACLConfigWithParams(nil))
	defer a.Shutdown()

	client := a.Client()

	qopts := &api.QueryOptions{Token: agent.TestDefaultInitialManagementToken}
	wopts := &api.WriteOptions{Token: agent.TestDefaultInitialManagementToken}

	freshCLI := func() (*cmd, *cli.MockUi) {
		ui := cli.NewMockUi()
		return New(ui), ui
	}

	// create a few things via the API
	_, _, err := client.Partitions().Create(context.Background(), &api.Partition{Name: "foo"}, wopts)
	require.NoError(t, err)

	args := []string{
		"-token", wopts.Token,
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-description", "foo",
	}

	c, ui := freshCLI()
	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	p, _, err := client.Partitions().Read(context.Background(), "foo", qopts)
	require.NoError(t, err)
	require.NotNil(t, p)
	require.Equal(t, "foo", p.Description)
}

func TestPartitionUpdate(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()

	client := a.Client()

	freshCLI := func() (*cmd, *cli.MockUi) {
		ui := cli.NewMockUi()
		return New(ui), ui
	}

	// create a few things via the API
	_, _, err := client.Partitions().Create(context.Background(), &api.Partition{Name: "foo"}, nil)
	require.NoError(t, err)

	args := []string{
		"-token", agent.TestDefaultInitialManagementToken,
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-description", "foo",
	}

	c, ui := freshCLI()
	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	p, _, err := client.Partitions().Read(context.Background(), "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, p)
	require.Equal(t, "foo", p.Description)
}
