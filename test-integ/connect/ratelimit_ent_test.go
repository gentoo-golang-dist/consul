//go:build consulent

package connect

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
)

// Spins up a one-server cluster with static-server and static-client.
// static-server is configured with ratelimits.
//
// static-client dials static-server until RequestsMaxBurst threshold
// is met and we get 429 Too Many Requests.
//
// static-client then sleeps for 1 second for the ratelimit bucket
// to refill then dials again to assert for a 200 OK.
//
// At the end, we check envoy stats to ensure that the number of
// requests that were allowed and denied match what we tracked.
func Test_Ratelimit(t *testing.T) {
	t.Parallel()

	staticServerSID := topology.NewServiceID("static-server", "default", "default")
	staticClientSID := topology.NewServiceID("static-client", "default", "default")

	clu := &topology.Config{
		Images: topology.Images{
			ConsulEnterprise: "hashicorp/consul-enterprise:local",
		},
		Networks: []*topology.Network{
			{Name: "dc1"},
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
						Name: "dc1-client1",
						Services: []*topology.Service{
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
						Name: "dc1-client2",
						Services: []*topology.Service{
							{
								ID:             staticClientSID,
								Image:          "docker.mirror.hashicorp.services/fortio/fortio",
								Port:           8080,
								EnvoyAdminPort: 19000,
								CheckTCP:       "127.0.0.1:8080",
								Command: []string{
									"server",
									"-http-port", "8080",
									"-redirect-port", "-disabled",
								},
								Upstreams: []*topology.Upstream{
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
						RateLimits: &api.RateLimits{
							InstanceLevel: api.InstanceLevelRateLimits{
								RequestsPerSecond: 1,
								RequestsMaxBurst:  2,
								Routes: []api.InstanceLevelRouteRateLimits{
									{
										PathPrefix:        "/admin",
										RequestsPerSecond: 5,
									},
								},
							},
						},
					},
					&api.ServiceIntentionsConfigEntry{
						Kind:      api.ServiceIntentions,
						Name:      "static-server",
						Partition: "default",
						Namespace: "default",
						Sources: []*api.SourceIntention{
							{
								Name:   "static-client",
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

	staticClient := sp.Topology().Clusters["dc1"].ServiceByID(
		topology.NewNodeID("dc1-client2", "default"),
		staticClientSID,
	)
	staticClientAddress := fmt.Sprintf("%s:%d", staticClient.Node.LocalAddress(), staticClient.Port)

	var (
		// Used to assert envoy stats at the end
		ok       int
		enforced int
	)

	t.Run("top-level ratelimiting", func(t *testing.T) {
		// The following url causes the static-client's fortio server to
		// fetch the ?url= param (the upstream static-server in our case).
		url := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClientAddress,
			url.QueryEscape("http://localhost:5000"),
		)

		t.Log("static-client sending two requests to static-server...")
		// We retry the first request until we get 200 OK since it may take a while
		// for the server to be available.
		// Use a custom retry.Timer since the default one usually times out too early.
		retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(r, err)
			defer resp.Body.Close()

			require.Equal(r, http.StatusOK, resp.StatusCode)
			ok++
		})
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, http.StatusOK, resp.StatusCode)
			ok++
		}
		t.Log("...ok, got two 200 responses")
		t.Log("static-client sending third request expecting ratelimiting...")
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
			enforced++
		}
		t.Log("...ok, got 429 response")
		t.Log("static-client sleeping for 1s then sending request...")
		time.Sleep(1 * time.Second)
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, http.StatusOK, resp.StatusCode)
			ok++
		}
		t.Log("...ok, got 200 response")
	})

	t.Run("route-level ratelimiting", func(t *testing.T) {
		// The following url causes the static-client's fortio server to
		// fetch the ?url= param (the upstream static-server in our case).
		url := fmt.Sprintf("http://%s/fortio/fetch2?url=%s", staticClientAddress,
			url.QueryEscape("http://localhost:5000/admin"),
		)

		t.Log("static-client sending five requests to static-server...")
		// We retry the first request until we get 200 OK since it may take a while
		// for the server to be available.
		// Use a custom retry.Timer since the default one usually times out too early.
		retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(r, err)
			defer resp.Body.Close()

			require.Equal(r, http.StatusOK, resp.StatusCode)
			ok++
		})
		for i := 0; i < 4; i++ {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, http.StatusOK, resp.StatusCode)
			ok++
		}
		t.Log("...ok, got five 200 responses")
		t.Log("static-client sending sixth request expecting ratelimiting...")
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
			enforced++
		}
		t.Log("...ok, got 429 response")
		t.Log("static-client sleeping for 1s then sending request...")
		time.Sleep(1 * time.Second)
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, http.StatusOK, resp.StatusCode)
			ok++
		}
		t.Log("...ok, got 200 response")
	})

	staticServer := sp.Topology().Clusters["dc1"].ServiceByID(
		topology.NewNodeID("dc1-client1", "default"),
		staticServerSID,
	)
	envoyAdminAddr := fmt.Sprintf("%s:%d", staticServer.Node.LocalAddress(), staticServer.EnvoyAdminPort)

	retry.Run(t, func(r *retry.R) {
		okStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=public_listener.http_local_rate_limit.ok", nil)
		require.NoError(r, err)
		assert.Equal(r, okStats, fmt.Sprintf("public_listener.http_local_rate_limit.ok: %d\n", ok))

		enforcedStats, _, err := libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter=public_listener.http_local_rate_limit.enforced", nil)
		require.NoError(r, err)
		assert.Equal(r, enforcedStats, fmt.Sprintf("public_listener.http_local_rate_limit.enforced: %d\n", enforced))
	})
}
