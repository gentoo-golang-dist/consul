//go:build consulent
// +build consulent

package expose

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testrpc"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestConnectExpose_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	a := agent.NewTestAgent(t, ``)
	client := a.Client()
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	{
		ap := client.Partitions()
		if _, _, err := ap.Create(context.Background(), &api.AdminPartition{Name: "edge"}, nil); err != nil {
			require.NoError(t, err)
		}
		if _, _, err := ap.Create(context.Background(), &api.AdminPartition{Name: "frontend"}, nil); err != nil {
			require.NoError(t, err)
		}

		ns := client.Namespaces()
		_, _, err := ns.Create(&api.Namespace{Name: "web"}, &api.WriteOptions{Partition: "frontend"})
		require.NoError(t, err)

		entry := client.ConfigEntries()
		_, _, err = entry.Set(&api.ProxyConfigEntry{
			Kind:      api.ProxyDefaults,
			Name:      api.ProxyConfigGlobal,
			Partition: "frontend",
			Config: map[string]interface{}{
				"Protocol": "http",
			},
		}, nil)
		require.NoError(t, err)
	}

	runStep(t, "add service", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-service=frontend/web/django",
			"-ingress-gateway=edge/default/ingress",
			"-port=8888",
			"-protocol=http",
		}

		code := c.Run(args)
		require.Zero(t, code, ui.ErrorWriter.String())

		entry, _, err := client.ConfigEntries().Get(api.IngressGateway, "ingress", &api.QueryOptions{Partition: "edge"})
		require.NoError(t, err)
		expected := &api.IngressGatewayConfigEntry{
			Kind:      api.IngressGateway,
			Name:      "ingress",
			Namespace: "default",
			Partition: "edge",
			Listeners: []api.IngressListener{
				{
					Port:     8888,
					Protocol: "http",
					Services: []api.IngressService{
						{
							Name:      "django",
							Namespace: "web",
							Partition: "frontend",
						},
					},
				},
			},
		}
		expected.CreateIndex = entry.GetCreateIndex()
		expected.ModifyIndex = entry.GetModifyIndex()
		require.Equal(t, expected, entry)

		ixns, _, err := client.Connect().Intentions(&api.QueryOptions{Partition: "edge"})
		require.NoError(t, err)
		require.Len(t, ixns, 1)

		expect := api.Intention{
			SourcePartition:      "edge",
			SourceNS:             "default",
			SourceName:           "ingress",
			DestinationPartition: "frontend",
			DestinationNS:        "web",
			DestinationName:      "django",
			Action:               api.IntentionActionAllow,
			SourceType:           api.IntentionSourceConsul,
			Precedence:           9,
			ModifyIndex:          ixns[0].ModifyIndex,
			CreateIndex:          ixns[0].CreateIndex,
		}
		require.Equal(t, ixns[0], &expect)
	})

	runStep(t, "add host for existing service", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-service=frontend/web/django",
			"-ingress-gateway=edge/default/ingress",
			"-port=8888",
			"-protocol=http",
			"-host=my.server",
		}

		code := c.Run(args)
		require.Zero(t, code, ui.ErrorWriter.String())

		entry, _, err := client.ConfigEntries().Get(api.IngressGateway, "ingress", &api.QueryOptions{Partition: "edge"})
		require.NoError(t, err)
		expected := &api.IngressGatewayConfigEntry{
			Kind:      api.IngressGateway,
			Name:      "ingress",
			Namespace: "default",
			Partition: "edge",
			Listeners: []api.IngressListener{
				{
					Port:     8888,
					Protocol: "http",
					Services: []api.IngressService{
						{
							Name:      "django",
							Namespace: "web",
							Partition: "frontend",
							Hosts:     []string{"my.server"},
						},
					},
				},
			},
		}
		expected.CreateIndex = entry.GetCreateIndex()
		expected.ModifyIndex = entry.GetModifyIndex()
		require.Equal(t, expected, entry)
	})

	runStep(t, "add second service", func(t *testing.T) {
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-service=frontend/web/ruby",
			"-ingress-gateway=edge/default/ingress",
			"-port=8888",
			"-protocol=http",
		}

		code := c.Run(args)
		require.Zero(t, code, ui.ErrorWriter.String())

		entry, _, err := client.ConfigEntries().Get(api.IngressGateway, "ingress", &api.QueryOptions{Partition: "edge"})
		require.NoError(t, err)
		expected := &api.IngressGatewayConfigEntry{
			Kind:      api.IngressGateway,
			Name:      "ingress",
			Namespace: "default",
			Partition: "edge",
			Listeners: []api.IngressListener{
				{
					Port:     8888,
					Protocol: "http",
					Services: []api.IngressService{
						{
							Name:      "django",
							Namespace: "web",
							Partition: "frontend",
							Hosts:     []string{"my.server"},
						},
						{
							Name:      "ruby",
							Namespace: "web",
							Partition: "frontend",
						},
					},
				},
			},
		}
		expected.CreateIndex = entry.GetCreateIndex()
		expected.ModifyIndex = entry.GetModifyIndex()
		require.Equal(t, expected, entry)
	})
}

func runStep(t *testing.T, name string, fn func(t *testing.T)) {
	t.Helper()
	if !t.Run(name, fn) {
		t.FailNow()
	}
}
