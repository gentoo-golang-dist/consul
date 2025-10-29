//go:build consulent

package connect

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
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
// static-client then waits for the ratelimit bucket to refill
// and dials again to assert for a 200 OK.
//
// At the end, we check envoy stats to ensure that the number of
// requests that were allowed and denied match what we tracked.
func Test_Ratelimit(t *testing.T) {
	t.Parallel()

	staticServerSID := topology.NewID("static-server", "default", "default")
	staticClientSID := topology.NewID("static-client", "default", "default")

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
						Services: []*topology.Workload{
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
						Services: []*topology.Workload{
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

	staticClient := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client2", "default"),
		staticClientSID,
	)
	staticClientAddress := net.JoinHostPort(staticClient.Node.LocalAddress(), strconv.Itoa(staticClient.Port))

	// Reset Envoy counters like fault injection test does
	staticServer := sp.Topology().Clusters["dc1"].WorkloadByID(
		topology.NewNodeID("dc1-client1", "default"),
		staticServerSID,
	)
	envoyAdminAddr := net.JoinHostPort(staticServer.Node.LocalAddress(), strconv.Itoa(staticServer.EnvoyAdminPort))

	_, err = libassert.ResetEnvoyCounters(client, envoyAdminAddr)
	require.NoError(t, err, "failed to reset envoy counters")

	var (
		// Used to assert envoy stats at the end
		ok       int
		enforced int
	)

	t.Run("top-level ratelimiting", func(t *testing.T) {
		url := fmt.Sprintf("http://%s/fortio/fetch2?url=http://127.0.0.1:5000&header=Host:static-server", staticClientAddress)
		t.Logf("Testing top-level rate limiting with URL: %s", url)

		// Two OK requests
		retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(r, err)
			defer resp.Body.Close()
			r.Logf("First request: status=%d", resp.StatusCode)
			require.Equal(r, http.StatusOK, resp.StatusCode)
			ok++
		})
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()
			t.Logf("Second request: status=%d", resp.StatusCode)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			ok++
		}

		// Third request should be limited
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()
			t.Logf("Third request (should be limited): status=%d", resp.StatusCode)
			require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
			enforced++
		}

		// Wait for bucket refill with retry, counting all rate-limited responses
		retry.RunWith(&retry.Timer{Timeout: 5 * time.Second, Wait: 200 * time.Millisecond}, t, func(r *retry.R) {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(r, err)
			defer resp.Body.Close()
			r.Logf("After bucket refill attempt: status=%d", resp.StatusCode)
			if resp.StatusCode == http.StatusTooManyRequests {
				enforced++ // Count retry-induced rate limiting
				r.Fatal("Still rate limited, retrying...")
			}
			require.Equal(r, http.StatusOK, resp.StatusCode)
			ok++
		})
	})

	t.Run("route-level ratelimiting", func(t *testing.T) {
		// Route-level ratelimiting
		url := fmt.Sprintf("http://%s/fortio/fetch2?url=http://127.0.0.1:5000/admin&header=Host:static-server", staticClientAddress)
		t.Logf("Testing route-level rate limiting with URL: %s", url)

		// Five OK requests
		retry.RunWith(&retry.Timer{Timeout: 60 * time.Second, Wait: time.Millisecond * 500}, t, func(r *retry.R) {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(r, err)
			defer resp.Body.Close()
			r.Logf("First admin request: status=%d", resp.StatusCode)
			require.Equal(r, http.StatusOK, resp.StatusCode)
			ok++
		})
		for i := 0; i < 4; i++ {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()
			t.Logf("Admin request %d: status=%d", i+2, resp.StatusCode)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			ok++
		}

		// Sixth should be limited
		{
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(t, err)
			defer resp.Body.Close()
			t.Logf("Sixth admin request (should be limited): status=%d", resp.StatusCode)
			require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
			enforced++
		}

		// Wait for bucket refill with retry, counting all rate-limited responses
		retry.RunWith(&retry.Timer{Timeout: 5 * time.Second, Wait: 200 * time.Millisecond}, t, func(r *retry.R) {
			resp, err := client.Post(url, "text/plain", nil)
			require.NoError(r, err)
			defer resp.Body.Close()
			r.Logf("After admin bucket refill attempt: status=%d", resp.StatusCode)
			if resp.StatusCode == http.StatusTooManyRequests {
				enforced++ // Count retry-induced rate limiting
				r.Fatal("Still rate limited, retrying...")
			}
			require.Equal(r, http.StatusOK, resp.StatusCode)
			ok++
		})
	})

	// Envoy stats validation - try multiple possible stat patterns
	retry.Run(t, func(r *retry.R) {
		// Try different possible stat patterns for rate limiting
		okFilters := []string{
			"public_listener.http_local_rate_limit.ok",
			"http.public_listener.http_local_rate_limit.ok",
			"inbound.http_local_rate_limit.ok",
			"http.local_rate_limit.ok",
			"http.inbound.http_local_rate_limit.ok",
		}
		enforcedFilters := []string{
			"public_listener.http_local_rate_limit.enforced",
			"http.public_listener.http_local_rate_limit.enforced",
			"inbound.http_local_rate_limit.enforced",
			"http.local_rate_limit.enforced",
			"http.inbound.http_local_rate_limit.enforced",
		}

		var okStats string
		var enforcedStats string
		var err error

		// Try to find working stat pattern for OK requests
		for _, f := range okFilters {
			okStats, _, err = libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter="+f, nil)
			if err == nil && okStats != "" && okStats != fmt.Sprintf("%s: 0\n", f) {
				r.Logf("Found OK stats with filter: %s = %s", f, okStats)
				break
			}
		}
		require.NoError(r, err, "failed to get OK stats")
		require.NotEmpty(r, okStats, "OK stats should not be empty")
		assert.Contains(r, okStats, fmt.Sprintf("%d", ok))

		// Try to find working stat pattern for enforced requests
		for _, f := range enforcedFilters {
			enforcedStats, _, err = libassert.GetEnvoyOutputWithClient(client, envoyAdminAddr, "stats?filter="+f, nil)
			if err == nil && enforcedStats != "" && enforcedStats != fmt.Sprintf("%s: 0\n", f) {
				r.Logf("Found enforced stats with filter: %s = %s", f, enforcedStats)
				break
			}
		}
		require.NoError(r, err, "failed to get enforced stats")
		require.NotEmpty(r, enforcedStats, "enforced stats should not be empty")
		assert.Contains(r, enforcedStats, fmt.Sprintf("%d", enforced))
	})
}
