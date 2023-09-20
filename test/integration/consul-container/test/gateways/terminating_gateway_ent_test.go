//go:build consulent
// +build consulent

package gateways

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/stretchr/testify/require"

	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
)

// TestTerminatingGatewayServiceDifferentNamespace tests that the terminating gateway lives in the
// default namespace and the external service lives in 'ns2'
func TestTerminatingGatewayServiceDifferentNamespace(t *testing.T) {
	t.Parallel()
	var deferClean utils.ResettableDefer
	defer deferClean.Execute()

	ns2 := "ns2"

	t.Logf("creating consul cluster")
	cluster, _, client := topology.NewCluster(t, &topology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:      "dc1",
			ConsulImageName: utils.GetLatestImageName(),
			ConsulVersion:   utils.LatestVersion,
		},
		ApplyDefaultProxySettings: true,
	})
	node := cluster.Clients()[0]

	// Creates an external server that is not part of consul (no proxy).
	t.Logf("creating external server: %s", externalServerName)
	externalServerPort := 8083
	externalServerGRPCPort := 8079
	externalServer, err := libservice.NewExampleService(
		context.Background(),
		externalServerName,
		externalServerPort,
		externalServerGRPCPort,
		node,
	)
	require.NoError(t, err)
	deferClean.Add(func() {
		_ = externalServer.Terminate()
	})

	// Register the external service in the ns2 namespace. Tell consul it is located on an 'external node' and not part
	// of the service mesh.
	registerExternalService(t, client, externalServerName, ns2, "", "localhost", externalServerPort)

	// Create the config entry for the external service that associates it with the terminating gateway.
	createTerminatingGatewayConfigEntry(t, client, "", ns2, externalServerName)

	// Create the terminating gateway in the default namespace.
	gwCfg := libservice.GatewayConfig{
		Name: api.TerminatingGateway,
		Kind: "terminating",
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, node)
	require.NoError(t, err)
	libassert.AssertContainerState(t, gatewayService, "running")
	libassert.CatalogServiceExists(t, client, gwCfg.Name, nil)

	// Creates a static client that is part of the mesh
	t.Logf("creating static client proxy")
	staticClient, err := libservice.CreateAndRegisterStaticClientSidecar(node, "", false, false, &libservice.ServiceOpts{
		Upstreams: []api.Upstream{{
			DestinationName:      externalServerName,
			DestinationNamespace: ns2,
			LocalBindAddress:     "0.0.0.0",
			LocalBindPort:        5000,
		}},
	})
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, "static-client-sidecar-proxy", nil)
	// Verify that the static client can reach the external service by going through the terminating gateway
	assertHTTPRequestToServiceAddress(t, staticClient, externalServerName, 5000, true)
}

// TestTerminatingGatewayServiceDifferentNamespace tests that both the terminating gateway and
// and the external service live in different non-default namespaces. The terminating gateway exists in 'ns1',
// externalService is in 'ns2'.
func TestTerminatingGatewayBothNonDefaultNamespaces(t *testing.T) {
	// - Term gw lives and service both live in a non-default partition
	t.Parallel()
	var deferClean utils.ResettableDefer
	defer deferClean.Execute()

	ns1 := "ns1"
	ns2 := "ns2"

	t.Logf("creating consul cluster")
	cluster, _, client := topology.NewCluster(t, &topology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:      "dc1",
			ConsulImageName: utils.GetLatestImageName(),
			ConsulVersion:   utils.LatestVersion,
		},
		ApplyDefaultProxySettings: true,
	})
	node := cluster.Clients()[0]

	// Creates an external server that is not part of consul (no proxy)
	t.Logf("creating external server: %s", externalServerName)
	externalServerPort := 8080
	externalServerGRPCPort := 8079
	externalServer, err := libservice.NewExampleService(
		context.Background(),
		externalServerName,
		externalServerPort,
		externalServerGRPCPort,
		node,
	)
	require.NoError(t, err)
	deferClean.Add(func() {
		_ = externalServer.Terminate()
	})

	createNamespace(t, client, ns1)

	// Register the external service in the 'ns2' namespace. Tell consul it is located on an 'external node'
	registerExternalService(t, client, externalServerName, ns2, "", "localhost", externalServerPort)

	// Create the config entry for the external service that associates it with the terminating gateway
	createTerminatingGatewayConfigEntry(t, client, ns1, ns2, externalServerName)

	// Create the terminating gateway in 'ns1'
	gwCfg := libservice.GatewayConfig{
		Name:      api.TerminatingGateway,
		Kind:      "terminating",
		Namespace: ns1,
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, node)
	require.NoError(t, err)
	libassert.AssertContainerState(t, gatewayService, "running")
	libassert.CatalogServiceExists(t, client, gwCfg.Name, &api.QueryOptions{Namespace: ns1})

	// Creates a static client that is part of the mesh
	t.Logf("creating static client proxy")
	staticClient, err := libservice.CreateAndRegisterStaticClientSidecar(node, "", false, false, &libservice.ServiceOpts{
		Upstreams: []api.Upstream{{
			DestinationName:      externalServerName,
			DestinationNamespace: ns2,
			LocalBindAddress:     "0.0.0.0",
			LocalBindPort:        5000,
		}},
	})
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, "static-client-sidecar-proxy", nil)
	t.Logf("message static-server")
	assertHTTPRequestToServiceAddress(t, staticClient, externalServerName, 5000, true)
}

func createNamespace(t *testing.T, consulClient *api.Client, namespace string) {
	t.Helper()

	if namespace != "" {
		t.Logf("creating the %s namespace in Consul", namespace)
		_, _, err := consulClient.Namespaces().Create(&api.Namespace{
			Name: namespace,
		}, nil)
		require.NoError(t, err)
	}
}
