//go:build consulent
// +build consulent

package basic

import (
	"fmt"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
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

	type svc struct {
		id       string
		locality *api.Locality
	}

	// Create a service and proxy instance
	svcs := []svc{
		{
			id: fmt.Sprintf("%s-%d", libservice.StaticServerServiceName, 0),
			locality: &api.Locality{
				Region: "us-west-2",
				Zone:   "us-west-2a",
			},
		},
		{
			id:       fmt.Sprintf("%s-%d", libservice.StaticServerServiceName, 1),
			locality: clientLocality,
		},
		{
			id: fmt.Sprintf("%s-%d", libservice.StaticServerServiceName, 2),
			locality: &api.Locality{
				Region: "us-west-1",
				Zone:   "us-west-2b",
			},
		},
	}

	var portByIndex []int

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

		portByIndex = append(portByIndex, 8080+i)
	}
	t.Logf("portByIndex: %v", portByIndex)

	libassert.CatalogServiceHasInstanceCount(t, client, "static-server-sidecar-proxy", 3, nil)
	libassert.CatalogServiceHasInstanceCount(t, client, libservice.StaticServerServiceName, 3, nil)

	// Create a client proxy instance with the server as an upstream
	clientConnectProxy, err := libservice.CreateAndRegisterStaticClientSidecar(node, "", false, false, nil)
	require.NoError(t, err)

	libassert.CatalogServiceExists(t, client, "static-client-sidecar-proxy", nil)
	_, port := clientConnectProxy.GetAddr()

	for _, s := range svcs {
		libassert.AssertContainerState(t, clientConnectProxy, "running")
		libassert.HTTPServiceEchoes(t, "localhost", port, "")
		libassert.WaitForFortioName(t, retry.ThirtySeconds(), fmt.Sprintf("http://localhost:%d", port), s.id, "")

		node.GetClient().Agent().ServiceDeregister(s.id)
	}
}
