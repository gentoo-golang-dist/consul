//go:build consulent
// +build consulent

package gateways

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"

	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
)

// TestTerminatingGatewayServiceDifferentNamespace tests that the terminating gateway lives in the
// default namespace and the external service lives in 'ns2'
func TestTerminatingGatewayServiceDifferentNamespace(t *testing.T) {
	// - Both term gw and service live in the same non-default ns
	// - Term gw lives and service both live in a non-default partition
	t.Parallel()
	var deferClean utils.ResettableDefer
	defer deferClean.Execute()

	staticNamespace := "ns2"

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

	t.Logf("creating static server")
	staticServerPort := 8080
	staticServerGRPCPort := 8079
	staticServer, err := libservice.NewExampleService(
		context.Background(),
		staticServerName,
		staticServerPort,
		staticServerGRPCPort,
		node,
	)
	require.NoError(t, err)
	deferClean.Add(func() {
		_ = staticServer.Terminate()
	})

	// Register the external service
	registerExternalService(t, client, staticNamespace, "")

	// Create the config entry for the terminating gateway.
	createTerminatingGatewayConfigEntry(t, client, "", staticNamespace, staticServerName)

	gwCfg := libservice.GatewayConfig{
		Name: api.TerminatingGateway,
		Kind: "terminating",
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, node)
	require.NoError(t, err)
	libassert.AssertContainerState(t, gatewayService, "running")
	libassert.CatalogServiceExists(t, client, gwCfg.Name, nil)

	t.Logf("creating static client proxy")
	staticClient, err := libservice.CreateAndRegisterStaticClientSidecar(node, "", false, true, nil)
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, "static-client-sidecar-proxy", nil)
	t.Logf("message static-server")
	assertHTTPRequestToServiceAddress(t, staticClient, staticServerName, staticServerPort, true)
}

// TestTerminatingGatewayServiceDifferentNamespace tests that both the terminating gateway and
// and the external service live in different non-default namespaces
func TestTerminatingGatewayBothNonDefaultNamespaces(t *testing.T) {
	// - Term gw lives and service both live in a non-default partition
	t.Parallel()
	var deferClean utils.ResettableDefer
	defer deferClean.Execute()

	gwNamespace := "ns1"
	staticNamespace := "ns2"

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

	t.Logf("creating static server")
	staticServerPort := 8080
	staticServerGRPCPort := 8079
	staticServer, err := libservice.NewExampleService(
		context.Background(),
		staticServerName,
		staticServerPort,
		staticServerGRPCPort,
		node,
	)
	require.NoError(t, err)
	deferClean.Add(func() {
		_ = staticServer.Terminate()
	})

	// Register the external service
	registerExternalService(t, client, staticNamespace, "")

	// Create the config entry for the terminating gateway.
	createTerminatingGatewayConfigEntry(t, client, "", staticNamespace, staticServerName)

	createNamespace(t, client, gwNamespace)

	gwCfg := libservice.GatewayConfig{
		Name:      api.TerminatingGateway,
		Kind:      "terminating",
		Namespace: gwNamespace,
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, node)
	require.NoError(t, err)
	libassert.AssertContainerState(t, gatewayService, "running")
	libassert.CatalogServiceExists(t, client, gwCfg.Name, &api.QueryOptions{Namespace: gwNamespace})

	t.Logf("creating static client proxy")
	staticClient, err := libservice.CreateAndRegisterStaticClientSidecar(node, "", false, true, nil)
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, "static-client-sidecar-proxy", nil)
	t.Logf("message static-server")
	assertHTTPRequestToServiceAddress(t, staticClient, staticServerName, staticServerPort, true)
}
