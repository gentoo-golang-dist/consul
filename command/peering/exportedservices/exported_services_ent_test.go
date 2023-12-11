// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package exportedservices

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

func TestExportedServicesCommand_Enterprise(t *testing.T) {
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

	_, _, err := acceptingClient.Partitions().Create(context.Background(), &api.Partition{
		Name: "partition",
	}, nil)
	require.NoError(t, err)

	_, _, err = acceptingClient.Namespaces().Create(&api.Namespace{
		Name:      "ns",
		Partition: "partition",
	}, nil)
	require.NoError(t, err)

	t.Run("exported-services with pretty print", func(t *testing.T) {
		// Generate token
		generateReq := api.PeeringGenerateTokenRequest{
			PeerName:  "foo",
			Partition: "partition",
			Meta: map[string]string{
				"env": "production",
			},
		}

		res, _, err := acceptingClient.Peerings().GenerateToken(context.Background(), generateReq, &api.WriteOptions{})
		require.NoError(t, err, "Could not generate peering token at acceptor for \"foo\"")

		// Establish peering
		establishReq := api.PeeringEstablishRequest{
			PeerName:     "bar",
			PeeringToken: res.PeeringToken,
			Meta: map[string]string{
				"env": "production",
			},
		}

		_, _, err = dialingClient.Peerings().Establish(context.Background(), establishReq, &api.WriteOptions{})
		require.NoError(t, err, "Could not establish peering for \"bar\"")

		_, _, err = acceptingClient.ConfigEntries().Set(&api.ExportedServicesConfigEntry{
			Name:      "partition",
			Partition: "partition",
			Services: []api.ExportedService{
				{
					Name: "web",
					Consumers: []api.ServiceConsumer{
						{
							Peer: "foo",
						},
					},
				},
				{
					Name:      "db",
					Namespace: "ns",
					Consumers: []api.ServiceConsumer{
						{
							Peer: "foo",
						},
					},
				},
			},
		}, nil)
		require.NoError(t, err)

		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + acceptor.HTTPAddr(),
			"-name=foo",
			"-partition=partition",
		}

		retry.Run(t, func(r *retry.R) {
			code := cmd.Run(args)
			require.Equal(r, 0, code)
			output := ui.OutputWriter.String()

			// Spot check some fields and values
			require.Contains(r, output, "Partition  Namespace  Service Name")
			require.Contains(r, output, "partition  ns         db")
			require.Contains(r, output, "partition  default    web")
		})
	})

	t.Run("exported-services with json", func(t *testing.T) {

		ui := cli.NewMockUi()
		cmd := New(ui)

		args := []string{
			"-http-addr=" + acceptor.HTTPAddr(),
			"-name=foo",
			"-format=json",
			"-partition=partition",
		}

		code := cmd.Run(args)
		require.Equal(t, 0, code)
		output := ui.OutputWriter.Bytes()
		output1 := ui.OutputWriter.String()
		fmt.Println(output1)

		var services []structs.ServiceID
		require.NoError(t, json.Unmarshal(output, &services))

		require.ElementsMatch(t, []structs.ServiceID{
			{
				ID: "web",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "partition",
					Namespace: "default",
				},
			},
			{
				ID: "db",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "partition",
					Namespace: "ns",
				},
			},
		}, services)
	})
}
