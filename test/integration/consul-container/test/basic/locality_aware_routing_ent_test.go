//go:build consulent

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

var (
	localSvcName     = fmt.Sprintf("%s-%s", libservice.StaticServerServiceName, "local")
	semiLocalSvcName = fmt.Sprintf("%s-%s", libservice.StaticServerServiceName, "semi-local")
	nonLocalSvcName  = fmt.Sprintf("%s-%s", libservice.StaticServerServiceName, "non-local")
)

func makeCluster(t *testing.T) *libcluster.Cluster {
	cluster, _, _ := topology.NewClusterWithConfig(t, &topology.ClusterConfig{
		NumServers:                1,
		NumClients:                1,
		ApplyDefaultProxySettings: true,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			// TODO(rb): fix the test to not need the service/envoy stack to use :8500
			AllowHTTPAnyway: true,
		}},
		`locality { region = "us-east-1", zone = "us-east-1b"}`, // server config
		`locality { region = "us-west-1", zone = "us-west-1b"}`, // client config
	)

	return cluster
}

func TestLocalityAwareRouting_Inheritance(t *testing.T) {
	t.Parallel()

	cluster := makeCluster(t)
	serverNode := cluster.Agents[0]
	clientNode := cluster.Agents[1]

	clientLocality := &api.Locality{
		Region: "us-west-1",
		Zone:   "us-west-1b",
	}

	runTest(t, cluster, clientLocality, []svc{
		{
			id: localSvcName,
			// No locality is set here so that it is inherited from the client node.
			node: clientNode,
		},
		{
			id: nonLocalSvcName,
			// No locality is set here so that it is inherited from the server node.
			node: serverNode,
		},
	})
}

func TestLocalityAwareRouting_ServiceLocality(t *testing.T) {
	t.Parallel()

	cluster := makeCluster(t)
	clientNode := cluster.Agents[1]

	clientLocality := &api.Locality{
		Region: "us-west-1",
		Zone:   "us-west-1b",
	}

	runTest(t, cluster, clientLocality, []svc{
		{
			id: localSvcName,
			// No locality is set here so that it is inherited from the node.
			node: clientNode,
		},
		{
			id: semiLocalSvcName,
			locality: &api.Locality{
				Region: "us-west-1",
				Zone:   "us-west-1a",
			},
			node: clientNode,
		},
		{
			id: nonLocalSvcName,
			locality: &api.Locality{
				Region: "us-east-1",
				Zone:   "us-east-1b",
			},
			node: clientNode,
		},
	})
}

type svc struct {
	node     libcluster.Agent
	id       string
	locality *api.Locality
}

// services should be ordered by their expected locality-based priority.
// This order is used during deregistration and failover verification.
func runTest(t *testing.T, cluster *libcluster.Cluster, clientLocality *api.Locality, services []svc) {
	node := cluster.Agents[0]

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

	// Register services in reverse order to ensure order does not impact prioritization.
	for i := len(services) - 1; i >= 0; i-- {
		s := services[i]
		serviceOpts := &libservice.ServiceOpts{
			Name:     libservice.StaticServerServiceName,
			ID:       s.id,
			HTTPPort: 8080 + i,
			GRPCPort: 8079 - i,
			Locality: s.locality,
		}

		// Create a service and proxy instance
		_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(s.node, serviceOpts)
		require.NoError(t, err)
	}

	libassert.CatalogServiceHasInstanceCount(t, node.GetClient(), "static-server-sidecar-proxy", len(services), nil)
	libassert.CatalogServiceHasInstanceCount(t, node.GetClient(), libservice.StaticServerServiceName, len(services), nil)

	// Create a client proxy instance with the server as an upstream.
	clientConnectProxy, err := libservice.CreateAndRegisterStaticClientSidecar(node, "", false, false,
		&libservice.ServiceOpts{
			Locality: clientLocality,
		},
	)
	require.NoError(t, err)

	libassert.CatalogServiceExists(t, node.GetClient(), "static-client-sidecar-proxy", nil)
	libassert.AssertContainerState(t, clientConnectProxy, "running")
	_, port := clientConnectProxy.GetAddr()

	// Test failover by deregistering each service in order of locality.
	for deregisteredSvcs, svc := range services {
		// Call target, expecting nearest locality that has not yet been deregistered.
		// Initial non-failing wait compensates for lag between service health updates and routing
		// changes becoming effective.
		libassert.WaitForFortioName(t, retry.ThirtySeconds(), fmt.Sprintf("http://localhost:%d", port), svc.id, "")
		ensureConsistentFortioName(t, port, svc.id)

		// Move to next failover target.
		deregisterService(t, svc.node.GetClient(), svc.id, len(services)-deregisteredSvcs)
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
	})
	t.Logf("service %s deregistered", id)
}
