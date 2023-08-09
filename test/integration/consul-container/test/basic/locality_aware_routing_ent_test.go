//go:build consulent
// +build consulent

package basic

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
)

func TestLocalityAwareRouting(t *testing.T) {
	t.Parallel()

	cluster, _, _ := topology.NewCluster(t, &topology.ClusterConfig{
		NumServers:                1,
		NumClients:                1,
		ApplyDefaultProxySettings: true,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			// TODO(rb): fix the test to not need the service/envoy stack to use :8500
			AllowHTTPAnyway: true,
		},
	})

	node := cluster.Agents[0]
	client := node.GetClient()

	clientLocality := &api.Locality{
		Region: "us-west-1",
		Zone:   "us-west-1b",
	}

	require.NoError(t, cluster.ConfigEntryWrite(&api.ServiceConfigEntry{
		Name:     libservice.StaticServerServiceName,
		Kind:     api.ServiceDefaults,
		Protocol: "http",
	}))

	require.NoError(t, cluster.ConfigEntryWrite(&api.ProxyConfigEntry{
		Name:                 api.ProxyConfigGlobal,
		Kind:                 api.ProxyDefaults,
		PrioritizeByLocality: &api.ServiceResolverPrioritizeByLocality{Mode: "failover"},
	}))

	// Create server instances.
	type svc struct {
		id       string
		locality *api.Locality
	}

	localSvcName := fmt.Sprintf("%s-%s", libservice.StaticServerServiceName, "local")
	semiLocalSvcName := fmt.Sprintf("%s-%s", libservice.StaticServerServiceName, "semi-local")
	nonLocalSvcName := fmt.Sprintf("%s-%s", libservice.StaticServerServiceName, "non-local")

	svcs := []svc{
		{
			id: nonLocalSvcName,
			locality: &api.Locality{
				Region: "us-west-2",
				Zone:   "us-west-2a",
			},
		},
		{
			id:       localSvcName,
			locality: clientLocality,
		},
		{
			id: semiLocalSvcName,
			locality: &api.Locality{
				Region: "us-west-1",
				Zone:   "us-west-2b",
			},
		},
	}

	for i, s := range svcs {
		serviceOpts := &libservice.ServiceOpts{
			Name:     libservice.StaticServerServiceName,
			ID:       s.id,
			HTTPPort: 8080 + i,
			GRPCPort: 8079 - i,
			Locality: s.locality,
		}

		// Create a service and proxy instance
		_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(node, serviceOpts)
		require.NoError(t, err)
	}

	libassert.CatalogServiceHasInstanceCount(t, client, "static-server-sidecar-proxy", 3, nil)
	libassert.CatalogServiceHasInstanceCount(t, client, libservice.StaticServerServiceName, 3, nil)

	// Create a client proxy instance with the server as an upstream.
	clientConnectProxy, err := libservice.CreateAndRegisterStaticClientSidecar(node, "", false, false,
		&libservice.ServiceOpts{
			Locality: clientLocality,
		},
	)
	require.NoError(t, err)

	libassert.CatalogServiceExists(t, client, "static-client-sidecar-proxy", nil)
	libassert.AssertContainerState(t, clientConnectProxy, "running")
	_, port := clientConnectProxy.GetAddr()

	// Test failover by deregistering each service in order of locality.
	for deregisteredSvcs, id := range []string{localSvcName, semiLocalSvcName, nonLocalSvcName} {
		// Call target, expecting nearest locality that has not yet been deregistered.
		// Initial non-failing wait compensates for lag between service health updates and routing
		// changes becoming effective.
		libassert.WaitForFortioName(t, retry.ThirtySeconds(), fmt.Sprintf("http://localhost:%d", port), id, "")
		ensureConsistentFortioName(t, port, id)

		// Move to next failover target.
		deregisterService(t, client, id, len(svcs)-deregisteredSvcs)
	}
}

func ensureConsistentFortioName(t *testing.T, port int, id string) {
	// Repeat calls to ensure we don't get false positives from random LB.
	for i := 0; i < 10; i++ {
		libassert.AssertFortioName(t, fmt.Sprintf("http://localhost:%d", port), id, "")
		time.Sleep(500 * time.Millisecond)
	}
}

func deregisterService(t *testing.T, client *api.Client, id string, expectedRemainingInstances int) {
	require.NoError(t, client.Agent().ServiceDeregister(id))

	// Ensure deregistration has taken effect per health checks.
	retry.RunWith(retry.ThirtySeconds(), t, func(r *retry.R) {
		svcs, _, err := client.Health().Service(id, "", true, nil)
		require.NoError(r, err)
		if len(svcs) > expectedRemainingInstances {
			r.Errorf("waiting on service removal (%d remaining)", len(svcs)-expectedRemainingInstances)
		}
		r.Logf("service %s deregistered", id)
	})
}
