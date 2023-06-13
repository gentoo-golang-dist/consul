//go:build consulent
// +build consulent

package gateways

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"

	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
)

func TestHTTPRouteAcrossPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// infrastructure set up
	listenerPort := 7009
	serviceHTTPPort := 7010
	serviceGRPCPort := 7011

	serviceName := randomName("foo", 16)
	gatewayName := randomName("gw", 16)
	routeName := randomName("route", 16)
	partitionName := generatePartitionName()

	cluster, client, _ := ClusterWithPortsAndPartitionsSetup(t, partitionName, listenerPort, serviceHTTPPort, serviceGRPCPort)
	statusCode := 200
	path := "/v1"

	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[2], &libservice.ServiceOpts{
		ID:        serviceName,
		Name:      serviceName,
		HTTPPort:  serviceHTTPPort,
		GRPCPort:  serviceGRPCPort,
		Partition: partitionName,
	},
		"-echo-server-default-params", fmt.Sprintf("status=%d", statusCode),
	)
	require.NoError(t, err)

	// write config entries
	proxyDefaults := &api.ProxyConfigEntry{
		Kind:      api.ProxyDefaults,
		Name:      api.ProxyConfigGlobal,
		Namespace: "", // proxy-defaults can only be set in the default namespace
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(proxyDefaults))

	proxyDefaults.Partition = partitionName

	require.NoError(t, cluster.ConfigEntryWrite(proxyDefaults))

	apiGateway := &api.APIGatewayConfigEntry{
		Kind: api.APIGateway,
		Name: gatewayName,
		Listeners: []api.APIGatewayListener{
			{
				Name:     "listener",
				Port:     listenerPort,
				Protocol: "http",
			},
		},
	}

	route := &api.HTTPRouteConfigEntry{
		Kind: api.HTTPRoute,
		Name: routeName,
		Parents: []api.ResourceReference{
			{
				Kind: api.APIGateway,
				Name: gatewayName,
			},
		},
		Rules: []api.HTTPRouteRule{
			{
				Services: []api.HTTPService{
					{
						Name:      serviceName,
						Partition: partitionName,
					},
				},
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: path,
						},
					},
				},
			},
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(apiGateway))
	require.NoError(t, cluster.ConfigEntryWrite(route))

	// create gateway service
	gwCfg := libservice.GatewayConfig{
		Name: gatewayName,
		Kind: "api",
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, cluster.Agents[0], listenerPort)

	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayName, nil)

	// make sure config entries have been properly created
	checkGatewayConfigEntry(t, client, gatewayName, nil)
	checkHTTPRouteConfigEntry(t, client, routeName, nil)

	gatewayPort, err := gatewayService.GetPort(listenerPort)
	require.NoError(t, err)

	checkRoute(t, gatewayPort, path, map[string]string{}, checkOptions{statusCode: statusCode, testName: "service"})
}

func TestHTTPRoutePathRewriteMultiplePartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// infrastructure set up
	listenerPort := 7009
	fooHTTPPort := 7010
	fooGRPCPort := 7011
	barHTTPPort := 7012
	barGRPCPort := 7013

	fooName := randomName("foo", 16)
	barName := randomName("bar", 16)
	gatewayName := randomName("gw", 16)
	invalidRouteName := randomName("route", 16)
	validRouteName := randomName("route", 16)
	partitionName := generatePartitionName()

	cluster, client, _ := ClusterWithPortsAndPartitionsSetup(t, partitionName, listenerPort, fooHTTPPort, fooGRPCPort, barHTTPPort, barGRPCPort)
	fooStatusCode := 400
	barStatusCode := 201
	fooPath := "/v1/foo"
	barPath := "/v1/bar"

	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[2], &libservice.ServiceOpts{
		ID:        fooName,
		Name:      fooName,
		HTTPPort:  fooHTTPPort,
		GRPCPort:  fooGRPCPort,
		Partition: partitionName,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", fooPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", fooStatusCode),
	)
	require.NoError(t, err)

	_, _, err = libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		ID:       barName,
		Name:     barName,
		HTTPPort: barHTTPPort,
		GRPCPort: barGRPCPort,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", barPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", barStatusCode),
	)
	require.NoError(t, err)

	fooUnrewritten := "/foo"
	barUnrewritten := "/bar"

	// write config entries
	proxyDefaults := &api.ProxyConfigEntry{
		Kind:      api.ProxyDefaults,
		Name:      api.ProxyConfigGlobal,
		Namespace: "", // proxy-defaults can only be set in the default namespace
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(proxyDefaults))

	proxyDefaults.Partition = partitionName

	require.NoError(t, cluster.ConfigEntryWrite(proxyDefaults))

	apiGateway := &api.APIGatewayConfigEntry{
		Kind: api.APIGateway,
		Name: gatewayName,
		Listeners: []api.APIGatewayListener{
			{
				Name:     "listener",
				Port:     listenerPort,
				Protocol: "http",
			},
		},
	}

	fooRoute := &api.HTTPRouteConfigEntry{
		Kind: api.HTTPRoute,
		Name: invalidRouteName,
		Parents: []api.ResourceReference{
			{
				Kind: api.APIGateway,
				Name: gatewayName,
			},
		},
		Hostnames: []string{
			"test.foo",
		},
		Rules: []api.HTTPRouteRule{
			{
				Filters: api.HTTPFilters{
					URLRewrite: &api.URLRewrite{
						Path: fooPath,
					},
				},
				Services: []api.HTTPService{
					{
						Name:      fooName,
						Partition: partitionName,
					},
				},
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: fooUnrewritten,
						},
					},
				},
			},
		},
	}

	barRoute := &api.HTTPRouteConfigEntry{
		Kind: api.HTTPRoute,
		Name: validRouteName,
		Parents: []api.ResourceReference{
			{
				Kind: api.APIGateway,
				Name: gatewayName,
			},
		},
		Hostnames: []string{
			"test.foo",
		},
		Rules: []api.HTTPRouteRule{
			{
				Filters: api.HTTPFilters{
					URLRewrite: &api.URLRewrite{
						Path: barPath,
					},
				},
				Services: []api.HTTPService{
					{
						Name: barName,
					},
				},
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: barUnrewritten,
						},
					},
				},
			},
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(apiGateway))
	require.NoError(t, cluster.ConfigEntryWrite(barRoute))
	require.NoError(t, cluster.ConfigEntryWrite(fooRoute))

	// create gateway service
	gwCfg := libservice.GatewayConfig{
		Name: gatewayName,
		Kind: "api",
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, cluster.Agents[0], listenerPort)

	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayName, nil)

	// make sure config entries have been properly created
	checkGatewayConfigEntry(t, client, gatewayName, nil)
	checkHTTPRouteConfigEntry(t, client, invalidRouteName, nil)
	checkHTTPRouteConfigEntry(t, client, validRouteName, nil)

	gatewayPort, err := gatewayService.GetPort(listenerPort)
	require.NoError(t, err)

	// NOTE: Hitting the debug path code overrides default expected value
	debugExpectedStatusCode := 200

	// hit foo, making sure path is being rewritten by hitting the debug page
	checkRoute(t, gatewayPort, fooUnrewritten, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: true, statusCode: debugExpectedStatusCode, testName: "foo service"})
	// make sure foo is being sent to proper service
	checkRoute(t, gatewayPort, fooUnrewritten+"/foo", map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, statusCode: fooStatusCode, testName: "foo service 2"})

	// hit bar, making sure its been rewritten
	checkRoute(t, gatewayPort, barUnrewritten, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: true, statusCode: debugExpectedStatusCode, testName: "bar service"})

	// hit bar, making sure its being sent to the proper service
	checkRoute(t, gatewayPort, barUnrewritten+"/bar", map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, statusCode: barStatusCode, testName: "bar service"})
}

// creates a cluster with
//   - 1 server agents and
//   - 1 client agent in the partition "ap1"
//   - 1 static-server is registered in "ap1"
//   - 1 static-client is registered in "default" partition
//
// returns cluster, client in default partition, client in partition "ap1"
func ClusterWithPortsAndPartitionsSetup(t *testing.T, partitionName string, ports ...int) (*libcluster.Cluster, *api.Client, *api.Client) {
	clusterConfig := &libtopology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			AllowHTTPAnyway:        true,
		},
		Ports:                     ports,
		ApplyDefaultProxySettings: true,
	}

	cluster, buildCtx, client := libtopology.NewCluster(t, clusterConfig)
	if partitionName != "" {
		partition := &api.Partition{Name: partitionName}
		_, _, err := client.Partitions().Create(context.Background(), partition, nil)
		require.NoError(t, err)
	}
	var retryJoin []string
	for i := 0; i < clusterConfig.NumServers; i++ {
		retryJoin = append(retryJoin, fmt.Sprintf("agent-%d", i))
	}
	// add one client to partition "ap1"
	configBuilder := libcluster.NewConfigBuilder(buildCtx).
		Client().
		Peering(true).
		Partition(partitionName).
		RetryJoin(retryJoin...)
	clientConf := configBuilder.ToAgentConfig(t)
	t.Logf("%s client config: \n%s", "dc1", clientConf.JSON)

	require.NoError(t, cluster.Add([]libcluster.Config{*clientConf}, true, ports...))

	clientNode := cluster.ClientsInPartition(partitionName)[0]
	clientAp1 := clientNode.GetClient()

	// assert members in partition
	libcluster.WaitForMembers(t, clientAp1, clusterConfig.NumServers+1)

	return cluster, client, clientAp1
}
