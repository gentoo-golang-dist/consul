//go:build consulent
// +build consulent

package list

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestNamespaceList_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

// TODO: add tests for partition
func TestNamespaceList(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, ``)
	defer a.Shutdown()
	client := a.Client()

	_, _, err := client.Namespaces().Create(&api.Namespace{
		Name: "foo",
	}, nil)

	require.NoError(t, err)

	_, _, err = client.Namespaces().Create(&api.Namespace{
		Name:        "bar",
		Description: "test",
	}, nil)

	require.NoError(t, err)

	ui := cli.NewMockUi()
	c := New(ui)

	args := []string{
		"-http-addr=" + a.HTTPAddr(),
		"-format", "json",
	}

	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	var namespaces []*api.Namespace
	require.NoError(t, json.Unmarshal(ui.OutputWriter.Bytes(), &namespaces))
	// 2 + the default
	require.Len(t, namespaces, 3)
}
