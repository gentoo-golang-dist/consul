//go:build consulent
// +build consulent

package write

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestAdminPartitionWrite_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestAdminPartitionWrite(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	ui := cli.NewMockUi()
	c := New(ui)

	c.testStdin = strings.NewReader(`
	name = "foo"
	description = "bar"
    `)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	ns, _, err := client.Partitions().Read(context.Background(), "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, "bar", ns.Description)

	c.testStdin = strings.NewReader(`{
		"Name": "foo",
		"Description": "updated"
    `)

	code = c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	ns, _, err = client.Partitions().Read(context.Background(), "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, "updated", ns.Description)
}
