//go:build consulent
// +build consulent

package upgrade

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/stretchr/testify/require"

	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
)

// Test partition crud using Current Clients and Latest GA Servers
func TestLatestGAServersWithCurrentClients_PartitionCRUD(t *testing.T) {
	testLatestGAServersWithCurrentClients_TenancyCRUD(t, "Partitions",
		func(t *testing.T, client *api.Client) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			// CRUD partitions
			partition, _, err := client.Partitions().Read(ctx, "default", nil)
			require.NoError(t, err)
			fmt.Printf("%+v\n", partition)
			require.NotNil(t, partition)
			require.Equal(t, "default", partition.Name)

			fooPartReq := api.Partition{Name: "foo-part"}
			fooPart, _, err := client.Partitions().Create(ctx, &api.Partition{Name: "foo-part"}, nil)
			require.NoError(t, err)
			require.NotNil(t, fooPart)
			require.Equal(t, "foo-part", fooPart.Name)

			partition, _, err = client.Partitions().Read(ctx, "foo-part", nil)
			require.NoError(t, err)
			require.NotNil(t, partition)
			require.Equal(t, "foo-part", partition.Name)

			fooPartReq.Description = "foo-part part"
			partition, _, err = client.Partitions().Update(ctx, &fooPartReq, nil)
			require.NoError(t, err)
			require.NotNil(t, partition)
			require.Equal(t, "foo-part", partition.Name)
			require.Equal(t, "foo-part part", partition.Description)
		},
		func(t *testing.T, client *api.Client) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			//Read partition again
			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				partition, _, err := client.Partitions().Read(ctx, "default", nil)
				require.NoError(r, err)
				require.NotNil(r, partition)
				require.Equal(r, "default", partition.Name)
			})

			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				partition, _, err := client.Partitions().Read(ctx, "foo-part", nil)
				require.NoError(r, err)
				require.NotNil(r, partition)
				require.Equal(r, "foo-part", partition.Name)
				require.Equal(r, "foo-part part", partition.Description)
			})
		},
	)
}

// Test namespace crud using Current Clients and Latest GA Servers
func TestLatestGAServersWithCurrentClients_NamespaceCRUD(t *testing.T) {
	testLatestGAServersWithCurrentClients_TenancyCRUD(t, "Namespaces",
		func(t *testing.T, client *api.Client) {
			// CRUD namespaces
			namespace, _, err := client.Namespaces().Read("default", nil)
			require.NoError(t, err)
			require.NotNil(t, namespace, "default namespace does not exist yet")
			require.Equal(t, "default", namespace.Name)

			fooNsReq := api.Namespace{Name: "foo-ns"}
			fooNs, _, err := client.Namespaces().Create(&api.Namespace{Name: "foo-ns"}, nil)
			require.NoError(t, err)
			require.NotNil(t, fooNs)
			require.Equal(t, "foo-ns", fooNs.Name)

			namespace, _, err = client.Namespaces().Read("foo-ns", nil)
			require.NoError(t, err)
			require.NotNil(t, namespace)
			require.Equal(t, "foo-ns", namespace.Name)

			fooNsReq.Description = "foo-ns ns"
			namespace, _, err = client.Namespaces().Update(&fooNsReq, nil)
			require.NoError(t, err)
			require.NotNil(t, namespace)
			require.Equal(t, "foo-ns", namespace.Name)
			require.Equal(t, "foo-ns ns", namespace.Description)
		},
		func(t *testing.T, client *api.Client) {
			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				namespace, _, err := client.Namespaces().Read("default", nil)
				require.NoError(r, err)
				require.NotNil(r, namespace)
				require.Equal(r, "default", namespace.Name)
			})
			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				namespace, _, err := client.Namespaces().Read("foo-ns", nil)
				require.NoError(r, err)
				require.NotNil(r, namespace)
				require.Equal(r, "foo-ns", namespace.Name)
				require.Equal(r, "foo-ns ns", namespace.Description)
			})
		},
	)
}

func testLatestGAServersWithCurrentClients_TenancyCRUD(
	t *testing.T,
	tenancyName string,
	createFn func(t *testing.T, client *api.Client),
	readFn func(t *testing.T, client *api.Client),
) {
	const (
		numServers = 3
		numClients = 2
	)

	// Create initial cluster
	cluster, _, _ := libtopology.NewCluster(t, &libtopology.ClusterConfig{
		NumServers: numServers,
		NumClients: numClients,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:      "dc1",
			ConsulImageName: utils.LatestImageName,
			ConsulVersion:   utils.LatestVersion,
		},
		ApplyDefaultProxySettings: true,
	})

	client := cluster.APIClient(0)
	libcluster.WaitForLeader(t, cluster, client)
	libcluster.WaitForMembers(t, client, 5)

	testutil.RunStep(t, "Create "+tenancyName, func(t *testing.T) {
		createFn(t, client)
	})

	testutil.RunStep(t, "Save snapshot", func(t *testing.T) {
		var err error
		_, _, err = client.Snapshot().Save(nil)
		require.NoError(t, err)
	})

	// TODO: why doesn't this use cluster.StandardUpgrade? maybe this predates it?
	testutil.RunStep(t, "Check "+tenancyName+" after upgrade", func(t *testing.T) {

		err := cluster.StandardUpgrade(t, context.Background(), utils.GetTargetImageName(), utils.TargetVersion)
		require.NoError(t, err)

		//get the client again as it changed after upgrade.
		client := cluster.APIClient(0)
		libcluster.WaitForLeader(t, cluster, client)

		// Read data again
		readFn(t, client)
	})
}

func TestPartition_DiscoveryChain(t *testing.T) {
	cluster, _, _ := libtopology.BasicClusterWithPartitionSetup(t, utils.LatestVersion)

	require.NoError(t, cluster.ConfigEntryWrite(&api.ProxyConfigEntry{
		Kind: api.ProxyDefaults,
		Name: "global",
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}))

	require.NoError(t, cluster.ConfigEntryWrite(&api.ProxyConfigEntry{
		Kind:      api.ProxyDefaults,
		Name:      "global",
		Partition: "ap1",
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}))

	clientConnectProxy, err := CreateAndRegisterStaticClientSidecarWith2Upstreams(cluster,
		[]string{"static-server-ap1", "static-server-2"}, false,
	)
	require.NoErrorf(t, err, "error creating client connect proxy in cluster %s", cluster.NetworkName)

	require.GreaterOrEqual(t, len(cluster.ClientsInPartition("ap1")), 1, "no client agent found in ap1")
	clientInAp1 := cluster.ClientsInPartition("ap1")[0]

	serviceOpts := &libservice.ServiceOpts{
		Name:     libservice.StaticServerServiceName,
		ID:       "static-server-ap1",
		HTTPPort: 8080,
		GRPCPort: 8079,
	}
	_, serverConnectProxyAP1, err := libservice.CreateAndRegisterStaticServerAndSidecar(
		clientInAp1, serviceOpts)
	require.NoError(t, err, "creating static-server-api1")

	serviceOpts = &libservice.ServiceOpts{
		Name:     libservice.StaticServer2ServiceName,
		ID:       "static-server-2-ap1",
		HTTPPort: 8081,
		GRPCPort: 8078,
	}
	_, server2ConnectProxyAP1, err := libservice.CreateAndRegisterStaticServerAndSidecar(
		clientInAp1, serviceOpts)
	require.NoError(t, err)

	serviceOpts = &libservice.ServiceOpts{
		Name:     libservice.StaticServer2ServiceName,
		ID:       "static-server-2-default",
		HTTPPort: 8081,
		GRPCPort: 8078,
	}
	_, server2ConnectProxy, err := libservice.CreateAndRegisterStaticServerAndSidecar(
		cluster.Clients()[0], serviceOpts)
	require.NoError(t, err)

	// resolver
	serviceResolver := &api.ServiceResolverConfigEntry{
		Kind:      api.ServiceResolver,
		Name:      "static-server-ap1",
		Partition: "default",
		Redirect: &api.ServiceResolverRedirect{
			Service:   libservice.StaticServerServiceName,
			Partition: "ap1",
		},
	}
	require.NoError(t, cluster.ConfigEntryWrite(serviceResolver))

	routerConfigEntry := &api.ServiceRouterConfigEntry{
		Kind:      api.ServiceRouter,
		Name:      libservice.StaticServer2ServiceName,
		Partition: "default",
		Routes: []api.ServiceRoute{
			{
				Match: &api.ServiceRouteMatch{
					HTTP: &api.ServiceRouteHTTPMatch{
						PathPrefix: "/ap1/",
					},
				},
				Destination: &api.ServiceRouteDestination{
					Service:       libservice.StaticServer2ServiceName,
					PrefixRewrite: "/",
					Partition:     "ap1",
				},
			},
		},
	}
	require.NoError(t, cluster.ConfigEntryWrite(routerConfigEntry))

	assertionFn := func() {
		_, appPorts := clientConnectProxy.GetAddrs()
		_, server2AdminPort := server2ConnectProxy.GetAdminAddr()
		_, serverAP1AdminPort := serverConnectProxyAP1.GetAdminAddr()
		_, server2AP1AdminPort := server2ConnectProxy.GetAdminAddr()
		libassert.AssertEnvoyRunning(t, server2AdminPort)
		libassert.AssertEnvoyRunning(t, serverAP1AdminPort)
		libassert.AssertEnvoyRunning(t, server2AP1AdminPort)

		libassert.AssertFortioName(t, fmt.Sprintf("http://localhost:%d", appPorts[0]), "static-server-ap1", "")
		libassert.AssertFortioName(t, fmt.Sprintf("http://localhost:%d", appPorts[1]), "static-server-2-default", "")
		libassert.AssertFortioName(t, fmt.Sprintf("http://localhost:%d/ap1", appPorts[1]), "static-server-2-ap1", "")
	}

	require.NoError(t, err)

	assertionFn()

	// upgrade
	require.NoError(t, cluster.StandardUpgrade(t, context.Background(), utils.GetTargetImageName(), utils.TargetVersion))
	require.NoErrorf(t, clientConnectProxy.Restart(), fmt.Sprintf("error restart proxy %s", clientConnectProxy.GetName()))
	require.NoError(t, serverConnectProxyAP1.Restart(), fmt.Sprintf("error restart proxy %s", serverConnectProxyAP1.GetName()))
	require.NoError(t, server2ConnectProxyAP1.Restart(), fmt.Sprintf("error restart proxy %s", server2ConnectProxyAP1.GetName()))
	require.NoError(t, server2ConnectProxy.Restart(), fmt.Sprintf("error restart proxy %s", server2ConnectProxy.GetName()))
	t.Log("all proxy containers restarted")

	assertionFn()
}

// TODO: partition ingress gateway
