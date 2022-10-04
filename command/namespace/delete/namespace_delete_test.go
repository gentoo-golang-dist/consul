//go:build consulent
// +build consulent

package delete

import (
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestNamespaceDelete_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

// TODO: add tests for partition
func TestNamespaceDelete(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	_, _, err := client.Namespaces().Create(&api.Namespace{
		Name: "foo",
	}, nil)

	require.NoError(t, err)

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"foo",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	// ensure the namespace was marked for deletion or has already been deleted
	ns, _, err := client.Namespaces().Read("foo", nil)
	if err != nil {
		require.Contains(t, err.Error(), "Unexpected response code: 404")
		require.Nil(t, ns)
	} else {
		require.NotNil(t, ns)
		require.NotNil(t, ns.DeletedAt)
		require.False(t, ns.DeletedAt.IsZero())
	}
}
