package connect

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	faultinjection "github.com/hashicorp/consul/agent/envoyextensions/enterprise/fault-injection"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
)

func Test_FaultInjection_Abort(t *testing.T) {
	staticServerSID := topology.NewID("static-server", "default", "default")
	staticClient1SID := topology.NewID("static-client1", "default", "default")

	clu := &topology.Config{
		Images: topology.Images{
			ConsulEnterprise: "hashicorp/consul-enterprise:local",
		},
		Networks: []*topology.Network{
			{
				Name: "dc1",
			},
		},
		Clusters: []*topology.Cluster{
			{
				Name: "dc1",
				Nodes: []*topology.Node{
					{
						Kind: topology.NodeKindServer,
						Name: "dc1-server1",
						Addresses: []*topology.Address{
							{Network: "dc1"},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client-for-server",
						Workloads: []*topology.Workload{
							{
								ID:             staticServerSID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
							},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client1",
						Workloads: []*topology.Workload{
							{
								ID:             staticClient1SID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
								Destinations: []*topology.Destination{
									{
										ID:        staticServerSID,
										LocalPort: 5000,
									},
								},
							},
						},
					},
				},
				Enterprise: true,
				InitialConfigEntries: []api.ConfigEntry{
					&api.ProxyConfigEntry{
						Kind:      api.ProxyDefaults,
						Name:      "global",
						Partition: "default",
						Config: map[string]any{
							"protocol": "http",
						},
					},
					&api.ServiceConfigEntry{
						Kind:      api.ServiceDefaults,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
					},
					&api.ServiceIntentionsConfigEntry{
						Kind:      api.ServiceIntentions,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
						Sources: []*api.SourceIntention{
							{
								Name:   "static-client1",
								Action: api.IntentionActionAllow,
							},
						},
					},
				},
			},
		},
	}

	sp := sprawltest.Launch(t, clu)

	client, err := sp.HTTPClientForCluster("dc1")
	require.NoError(t, err)

	staticClient1 := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client1", "default"),
		staticClient1SID,
	)
	staticClient1Address := fmt.Sprintf("%s:%d", staticClient1.Node.LocalAddress(), staticClient1.Port)

	staticServer := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client-for-server", "default"),
		staticServerSID,
	)
	envoyAdminAddr := fmt.Sprintf("%s:%d", staticServer.Node.LocalAddress(), staticServer.EnvoyAdminPort)

	p := staticServer.ExposedEnvoyAdminPort
	t.Logf("static-server envoy admin: http://localhost:%d", p)

	p = staticClient1.ExposedEnvoyAdminPort
	t.Logf("static-client1 envoy admin: http://localhost:%d", p)

	url1 := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClient1Address,
		url.QueryEscape("http://localhost:5000"),
	)

	_, err = libassert.ResetEnvoyCounters(client, envoyAdminAddr)
	require.NoError(t, err, "failed to reset envoy counters")

	t.Log("waiting for static-client1 -> static-server")
	// Verify static-client-1 can reach static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url1, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusOK, resp.StatusCode)
	})
	t.Log("static-client1 -> static-server OK")

	t.Log("Applying fault-injection abort filter")
	clu.Cluster("dc1").InitialConfigEntries[1] = &api.ServiceConfigEntry{
		Kind:      api.ServiceDefaults,
		Name:      "static-server",
		Partition: "default",
		Namespace: "default",
		Protocol:  "http",
		EnvoyExtensions: []api.EnvoyExtension{{
			Name: faultinjection.Name,
			Arguments: map[string]any{
				"Config": map[string]any{
					"Abort": map[string]any{
						"Percentage": 100,
						"HTTPStatus": http.StatusTeapot,
					},
					"Delay": map[string]any{
						"Percentage": 0,
						"Duration":   0,
					},
					"Bandwidth": map[string]any{
						"Percentage": 0,
						"Limit":      0,
					},
				},
			},
		}},
	}

	require.NoError(t, sp.Relaunch(clu))

	t.Log("waiting for static-client1 -> static-server to be aborted by filter")
	// Verify static-client1 requests are aborted by static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url1, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusTeapot, resp.StatusCode)
	})
	t.Log("static-client1 -> static-server filter OK")

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.aborts_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.aborts_injected: %d\n", 1), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.delays_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.delays_injected: %d\n", 0), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.response_rl_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.response_rl_injected: %d\n", 0), enforcedStats)
	})
}

func Test_FaultInjection_Abort_With_Downstream(t *testing.T) {
	staticServerSID := topology.NewID("static-server", "default", "default")
	staticClient1SID := topology.NewID("static-client1", "default", "default")
	staticClient2SID := topology.NewID("static-client2", "default", "default")

	clu := &topology.Config{
		Images: topology.Images{
			ConsulEnterprise: "hashicorp/consul-enterprise:local",
		},
		Networks: []*topology.Network{
			{
				Name: "dc1",
			},
		},
		Clusters: []*topology.Cluster{
			{
				Name: "dc1",
				Nodes: []*topology.Node{
					{
						Kind: topology.NodeKindServer,
						Name: "dc1-server1",
						Addresses: []*topology.Address{
							{Network: "dc1"},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client-for-server",
						Workloads: []*topology.Workload{
							{
								ID:             staticServerSID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
							},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client1",
						Workloads: []*topology.Workload{
							{
								ID:             staticClient1SID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
								Destinations: []*topology.Destination{
									{
										ID:        staticServerSID,
										LocalPort: 5000,
									},
								},
							},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client2",
						Workloads: []*topology.Workload{
							{
								ID:             staticClient2SID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
								Destinations: []*topology.Destination{
									{
										ID:        staticServerSID,
										LocalPort: 5000,
									},
								},
							},
						},
					},
				},
				Enterprise: true,
				InitialConfigEntries: []api.ConfigEntry{
					&api.ProxyConfigEntry{
						Kind:      api.ProxyDefaults,
						Name:      "global",
						Partition: "default",
						Config: map[string]any{
							"protocol": "http",
						},
					},
					&api.ServiceConfigEntry{
						Kind:      api.ServiceDefaults,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
					},
					&api.ServiceIntentionsConfigEntry{
						Kind:      api.ServiceIntentions,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
						Sources: []*api.SourceIntention{
							{
								Name:   "static-client1",
								Action: api.IntentionActionAllow,
							},
							{
								Name:   "static-client2",
								Action: api.IntentionActionAllow,
							},
						},
					},
				},
			},
		},
	}

	sp := sprawltest.Launch(t, clu)

	client, err := sp.HTTPClientForCluster("dc1")
	require.NoError(t, err)

	staticClient1 := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client1", "default"),
		staticClient1SID,
	)
	staticClient1Address := fmt.Sprintf("%s:%d", staticClient1.Node.LocalAddress(), staticClient1.Port)

	staticClient2 := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client2", "default"),
		staticClient2SID,
	)
	staticClient2Address := fmt.Sprintf("%s:%d", staticClient2.Node.LocalAddress(), staticClient2.Port)

	staticServer := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client-for-server", "default"),
		staticServerSID,
	)
	envoyAdminAddr := fmt.Sprintf("%s:%d", staticServer.Node.LocalAddress(), staticServer.EnvoyAdminPort)

	p := staticServer.ExposedEnvoyAdminPort
	t.Logf("static-server envoy admin: http://localhost:%d", p)

	p = staticClient1.ExposedEnvoyAdminPort
	t.Logf("static-client1 envoy admin: http://localhost:%d", p)

	url1 := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClient1Address,
		url.QueryEscape("http://localhost:5000"),
	)

	url2 := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClient2Address,
		url.QueryEscape("http://localhost:5000"),
	)

	_, err = libassert.ResetEnvoyCounters(client, envoyAdminAddr)
	require.NoError(t, err, "failed to reset envoy counters")

	t.Log("waiting for static-client1 -> static-server")
	// Verify static-client-1 can reach static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url1, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusOK, resp.StatusCode)
	})
	t.Log("static-client1 -> static-server OK")

	t.Log("waiting for static-client2 -> static-server")
	// Verify static-client-2 can reach static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url2, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusOK, resp.StatusCode)
	})
	t.Log("static-client2 -> static-server OK")

	t.Log("Applying fault-injection abort filter")
	clu.Cluster("dc1").InitialConfigEntries[1] = &api.ServiceConfigEntry{
		Kind:      api.ServiceDefaults,
		Name:      "static-server",
		Partition: "default",
		Namespace: "default",
		Protocol:  "http",
		EnvoyExtensions: []api.EnvoyExtension{{
			Name: faultinjection.Name,
			Arguments: map[string]any{
				"Config": map[string]any{
					"Abort": map[string]any{
						"Percentage": 100,
						"HTTPStatus": http.StatusTeapot,
					},
					"Delay": map[string]any{
						"Percentage": 0,
						"Duration":   0,
					},
					"Bandwidth": map[string]any{
						"Percentage": 0,
						"Limit":      0,
					},
					"DownstreamServices": []string{
						"static-client1", // -sidecar-proxy appended
					},
				},
			},
		}},
	}

	require.NoError(t, sp.Relaunch(clu))

	t.Log("waiting for static-client1 -> static-server to be aborted by filter")
	// Verify static-client1 requests are aborted by static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url1, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusTeapot, resp.StatusCode)
	})
	t.Log("static-client1 -> static-server filter OK")

	t.Log("waiting for static-client2 -> static-server")
	// Verify static-client-2 can reach static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url2, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusOK, resp.StatusCode)
	})
	t.Log("static-client2 -> static-server OK")

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.aborts_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.aborts_injected: %d\n", 1), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.delays_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.delays_injected: %d\n", 0), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.response_rl_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.response_rl_injected: %d\n", 0), enforcedStats)
	})
}

func Test_FaultInjection_Abort_With_Header(t *testing.T) {
	staticServerSID := topology.NewID("static-server", "default", "default")
	staticClient1SID := topology.NewID("static-client1", "default", "default")

	clu := &topology.Config{
		Images: topology.Images{
			ConsulEnterprise: "hashicorp/consul-enterprise:local",
		},
		Networks: []*topology.Network{
			{
				Name: "dc1",
			},
		},
		Clusters: []*topology.Cluster{
			{
				Name: "dc1",
				Nodes: []*topology.Node{
					{
						Kind: topology.NodeKindServer,
						Name: "dc1-server1",
						Addresses: []*topology.Address{
							{Network: "dc1"},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client-for-server",
						Workloads: []*topology.Workload{
							{
								ID:             staticServerSID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
							},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client1",
						Workloads: []*topology.Workload{
							{
								ID:             staticClient1SID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
								Destinations: []*topology.Destination{
									{
										ID:        staticServerSID,
										LocalPort: 5000,
									},
								},
							},
						},
					},
				},
				Enterprise: true,
				InitialConfigEntries: []api.ConfigEntry{
					&api.ProxyConfigEntry{
						Kind:      api.ProxyDefaults,
						Name:      "global",
						Partition: "default",
						Config: map[string]any{
							"protocol": "http",
						},
					},
					&api.ServiceConfigEntry{
						Kind:      api.ServiceDefaults,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
					},
					&api.ServiceIntentionsConfigEntry{
						Kind:      api.ServiceIntentions,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
						Sources: []*api.SourceIntention{
							{
								Name:   "static-client1",
								Action: api.IntentionActionAllow,
							},
						},
					},
				},
			},
		},
	}

	sp := sprawltest.Launch(t, clu)

	client, err := sp.HTTPClientForCluster("dc1")
	require.NoError(t, err)

	staticClient1 := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client1", "default"),
		staticClient1SID,
	)
	staticClient1Address := fmt.Sprintf("%s:%d", staticClient1.Node.LocalAddress(), staticClient1.Port)

	staticServer := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client-for-server", "default"),
		staticServerSID,
	)
	envoyAdminAddr := fmt.Sprintf("%s:%d", staticServer.Node.LocalAddress(), staticServer.EnvoyAdminPort)

	p := staticServer.ExposedEnvoyAdminPort
	t.Logf("static-server envoy admin: http://localhost:%d", p)

	p = staticClient1.ExposedEnvoyAdminPort
	t.Logf("static-client1 envoy admin: http://localhost:%d", p)

	url1 := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClient1Address,
		url.QueryEscape("http://localhost:5000"),
	)

	_, err = libassert.ResetEnvoyCounters(client, envoyAdminAddr)
	require.NoError(t, err, "failed to reset envoy counters")

	t.Log("waiting for static-client1 -> static-server")
	// Verify static-client-1 can reach static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url1, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusOK, resp.StatusCode)
	})
	t.Log("static-client1 -> static-server OK")

	t.Log("Applying fault-injection abort filter")
	clu.Cluster("dc1").InitialConfigEntries[1] = &api.ServiceConfigEntry{
		Kind:      api.ServiceDefaults,
		Name:      "static-server",
		Partition: "default",
		Namespace: "default",
		Protocol:  "http",
		EnvoyExtensions: []api.EnvoyExtension{{
			Name: faultinjection.Name,
			Arguments: map[string]any{
				"Config": map[string]any{
					"Headers": []map[string]any{
						{
							"Name":  "x-fault-injection",
							"Exact": "foobar",
						},
					},
					"Abort": map[string]any{
						"Percentage": 100,
						"HTTPStatus": http.StatusTeapot,
					},
					"Delay": map[string]any{
						"Percentage": 0,
						"Duration":   0,
					},
					"Bandwidth": map[string]any{
						"Percentage": 0,
						"Limit":      0,
					},
				},
			},
		}},
	}

	require.NoError(t, sp.Relaunch(clu))

	t.Log("waiting for static-client1 -> static-server without header match")
	// Verify static-client1 requests are not aborted by static-server when header not included
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		resp, err := client.Post(url1, "text/plain", nil)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusOK, resp.StatusCode)
	})
	t.Log("static-client1 -> static-server filter OK")

	t.Log("waiting for static-client1 -> static-server with header match to be aborted")
	// Verify static-client1 requests are aborted by static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		req, err := http.NewRequest(http.MethodPost, url1, nil)
		require.NoError(r, err)

		req.Header.Add("Content-Type", "text/plain")
		req.Header.Add("x-fault-injection", "foobar")

		resp, err := client.Do(req)
		require.NoError(r, err)
		defer resp.Body.Close()

		require.Equal(r, http.StatusTeapot, resp.StatusCode)
	})
	t.Log("static-client1 -> static-server filter OK")

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.aborts_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.aborts_injected: %d\n", 1), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.delays_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.delays_injected: %d\n", 0), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.response_rl_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.response_rl_injected: %d\n", 0), enforcedStats)
	})
}

func Test_FaultInjection_Delay(t *testing.T) {
	staticServerSID := topology.NewID("static-server", "default", "default")
	staticClient1SID := topology.NewID("static-client1", "default", "default")

	clu := &topology.Config{
		Images: topology.Images{
			ConsulEnterprise: "hashicorp/consul-enterprise:local",
		},
		Networks: []*topology.Network{
			{
				Name: "dc1",
			},
		},
		Clusters: []*topology.Cluster{
			{
				Name: "dc1",
				Nodes: []*topology.Node{
					{
						Kind: topology.NodeKindServer,
						Name: "dc1-server1",
						Addresses: []*topology.Address{
							{Network: "dc1"},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client-for-server",
						Workloads: []*topology.Workload{
							{
								ID:             staticServerSID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
							},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client1",
						Workloads: []*topology.Workload{
							{
								ID:             staticClient1SID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
								Destinations: []*topology.Destination{
									{
										ID:        staticServerSID,
										LocalPort: 5000,
									},
								},
							},
						},
					},
				},
				Enterprise: true,
				InitialConfigEntries: []api.ConfigEntry{
					&api.ProxyConfigEntry{
						Kind:      api.ProxyDefaults,
						Name:      "global",
						Partition: "default",
						Config: map[string]any{
							"protocol": "http",
						},
					},
					&api.ServiceConfigEntry{
						Kind:      api.ServiceDefaults,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
					},
					&api.ServiceIntentionsConfigEntry{
						Kind:      api.ServiceIntentions,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
						Sources: []*api.SourceIntention{
							{
								Name:   "static-client1",
								Action: api.IntentionActionAllow,
							},
						},
					},
				},
			},
		},
	}

	sp := sprawltest.Launch(t, clu)

	client, err := sp.HTTPClientForCluster("dc1")
	require.NoError(t, err)

	staticClient1 := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client1", "default"),
		staticClient1SID,
	)
	staticClient1Address := fmt.Sprintf("%s:%d", staticClient1.Node.LocalAddress(), staticClient1.Port)

	staticServer := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client-for-server", "default"),
		staticServerSID,
	)
	envoyAdminAddr := fmt.Sprintf("%s:%d", staticServer.Node.LocalAddress(), staticServer.EnvoyAdminPort)

	p := staticServer.ExposedEnvoyAdminPort
	t.Logf("static-server envoy admin: http://localhost:%d", p)

	p = staticClient1.ExposedEnvoyAdminPort
	t.Logf("static-client1 envoy admin: http://localhost:%d", p)

	url1 := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClient1Address,
		url.QueryEscape("http://localhost:5000"),
	)

	_, err = libassert.ResetEnvoyCounters(client, envoyAdminAddr)
	require.NoError(t, err, "failed to reset envoy counters")

	t.Log("Applying fault-injection delay filter")
	clu.Cluster("dc1").InitialConfigEntries[1] = &api.ServiceConfigEntry{
		Kind:      api.ServiceDefaults,
		Name:      "static-server",
		Partition: "default",
		Namespace: "default",
		Protocol:  "http",
		EnvoyExtensions: []api.EnvoyExtension{{
			Name: faultinjection.Name,
			Arguments: map[string]any{
				"Config": map[string]any{
					"Abort": map[string]any{
						"Percentage": 0,
						"HTTPStatus": http.StatusOK,
					},
					"Delay": map[string]any{
						"Percentage": 100,
						"Duration":   1000,
					},
					"Bandwidth": map[string]any{
						"Percentage": 0,
						"Limit":      0,
					},
				},
			},
		}},
	}

	require.NoError(t, sp.Relaunch(clu))

	t.Log("waiting for static-client1 -> static-server to be delayed by filter")
	// Verify static-client1 requests are aborted by static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		t0 := time.Now()

		resp, err := client.Post(url1, "text/plain", nil)
		elapsed := time.Since(t0)

		require.NoError(r, err)
		defer resp.Body.Close()

		require.Greater(r, elapsed, time.Second)
	})
	t.Log("static-client1 -> static-server filter OK")

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.aborts_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.aborts_injected: %d\n", 0), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.delays_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.delays_injected: %d\n", 1), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.response_rl_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.response_rl_injected: %d\n", 0), enforcedStats)
	})
}

func Test_FaultInjection_Bandwidth(t *testing.T) {
	staticServerSID := topology.NewID("static-server", "default", "default")
	staticClient1SID := topology.NewID("static-client1", "default", "default")

	clu := &topology.Config{
		Images: topology.Images{
			ConsulEnterprise: "hashicorp/consul-enterprise:local",
		},
		Networks: []*topology.Network{
			{
				Name: "dc1",
			},
		},
		Clusters: []*topology.Cluster{
			{
				Name: "dc1",
				Nodes: []*topology.Node{
					{
						Kind: topology.NodeKindServer,
						Name: "dc1-server1",
						Addresses: []*topology.Address{
							{Network: "dc1"},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client-for-server",
						Workloads: []*topology.Workload{
							{
								ID:             staticServerSID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
							},
						},
					},
					{
						Kind: topology.NodeKindClient,
						Name: "dc1-client1",
						Workloads: []*topology.Workload{
							{
								ID:             staticClient1SID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
								Destinations: []*topology.Destination{
									{
										ID:        staticServerSID,
										LocalPort: 5000,
									},
								},
							},
						},
					},
				},
				Enterprise: true,
				InitialConfigEntries: []api.ConfigEntry{
					&api.ProxyConfigEntry{
						Kind:      api.ProxyDefaults,
						Name:      "global",
						Partition: "default",
						Config: map[string]any{
							"protocol": "http",
						},
					},
					&api.ServiceConfigEntry{
						Kind:      api.ServiceDefaults,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
					},
					&api.ServiceIntentionsConfigEntry{
						Kind:      api.ServiceIntentions,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
						Sources: []*api.SourceIntention{
							{
								Name:   "static-client1",
								Action: api.IntentionActionAllow,
							},
						},
					},
				},
			},
		},
	}

	sp := sprawltest.Launch(t, clu)

	client, err := sp.HTTPClientForCluster("dc1")
	require.NoError(t, err)

	staticClient1 := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client1", "default"),
		staticClient1SID,
	)
	staticClient1Address := fmt.Sprintf("%s:%d", staticClient1.Node.LocalAddress(), staticClient1.Port)

	staticServer := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client-for-server", "default"),
		staticServerSID,
	)
	envoyAdminAddr := fmt.Sprintf("%s:%d", staticServer.Node.LocalAddress(), staticServer.EnvoyAdminPort)

	p := staticServer.ExposedEnvoyAdminPort
	t.Logf("static-server envoy admin: http://localhost:%d", p)

	p = staticClient1.ExposedEnvoyAdminPort
	t.Logf("static-client1 envoy admin: http://localhost:%d", p)

	url1 := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClient1Address,
		url.QueryEscape("http://localhost:5000"),
	)

	_, err = libassert.ResetEnvoyCounters(client, envoyAdminAddr)
	require.NoError(t, err, "failed to reset envoy counters")

	t.Log("Applying fault-injection bandwidth filter")
	clu.Cluster("dc1").InitialConfigEntries[1] = &api.ServiceConfigEntry{
		Kind:      api.ServiceDefaults,
		Name:      "static-server",
		Partition: "default",
		Namespace: "default",
		Protocol:  "http",
		EnvoyExtensions: []api.EnvoyExtension{{
			Name: faultinjection.Name,
			Arguments: map[string]any{
				"Config": map[string]any{
					"Abort": map[string]any{
						"Percentage": 0,
						"HTTPStatus": http.StatusOK,
					},
					"Delay": map[string]any{
						"Percentage": 0,
						"Duration":   0,
					},
					"Bandwidth": map[string]any{
						"Percentage": 100,
						"Limit":      1, // 1 KiB/s limit
					},
				},
			},
		}},
	}

	require.NoError(t, sp.Relaunch(clu))

	t.Log("waiting for static-client1 -> static-server to be limited by filter")
	// Verify static-client1 requests are aborted by static-server
	retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
		payload := bytes.Repeat([]byte{'a'}, 1000) // 1KB

		resp, err := client.Post(url1, "text/plain", bytes.NewReader(payload))

		require.NoError(r, err)

		defer resp.Body.Close()

		require.Equal(r, resp.StatusCode, http.StatusOK)
	})
	t.Log("static-client1 -> static-server filter OK")

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.aborts_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.aborts_injected: %d\n", 0), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.delays_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.delays_injected: %d\n", 0), enforcedStats)
	})

	retry.Run(t, func(r *retry.R) {
		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=http.public_listener.fault.response_rl_injected", nil)
		require.NoError(r, err)
		assert.Equal(r, fmt.Sprintf("http.public_listener.fault.response_rl_injected: %d\n", 1), enforcedStats)
	})
}
