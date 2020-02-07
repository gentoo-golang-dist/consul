// +build consulent

package write

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestConfigWrite_Enterprise(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, t.Name(), ``)
	defer a.Shutdown()
	client := a.Client()

	ui := cli.NewMockUi()
	c := New(ui)

	// Create a namespace.
	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create a service entry in the default namespace.
	{
		f := testutil.TempFile(t, "config-write-svc-web.hcl")
		defer os.Remove(f.Name())
		_, err := f.WriteString(`
		Kind = "service-defaults"
		Name = "web"
		Protocol = "udp"
		`)

		require.NoError(t, err)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			f.Name(),
		}

		code := c.Run(args)
		require.Empty(t, ui.ErrorWriter.String())
		require.Equal(t, 0, code)
	}

	// Create an entry with the same name in the foo namespace.
	{
		f := testutil.TempFile(t, "config-write-svc-web-ns.hcl")
		defer os.Remove(f.Name())
		_, err := f.WriteString(`
		Kind = "service-defaults"
		Name = "web"
		Protocol = "http"
		`)

		require.NoError(t, err)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-namespace", "foo",
			f.Name(),
		}

		code := c.Run(args)
		require.Empty(t, ui.ErrorWriter.String())
		require.Equal(t, 0, code)
	}

	// Make sure we can read the right service entry with the namespace flag.
	{
		entry, _, err := client.ConfigEntries().Get("service-defaults", "web", nil)
		require.NoError(t, err)
		svc, ok := entry.(*api.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, api.ServiceDefaults, svc.Kind)
		require.Equal(t, "web", svc.Name)
		require.Equal(t, "udp", svc.Protocol)
	}
	{
		entry, _, err := client.ConfigEntries().Get("service-defaults", "web", &api.QueryOptions{Namespace: "foo"})
		require.NoError(t, err)
		svc, ok := entry.(*api.ServiceConfigEntry)
		require.True(t, ok)
		require.Equal(t, api.ServiceDefaults, svc.Kind)
		require.Equal(t, "web", svc.Name)
		require.Equal(t, "http", svc.Protocol)
	}
}
