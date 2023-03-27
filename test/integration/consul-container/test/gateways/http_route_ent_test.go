//go:build consulent
// +build consulent

package gateways

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
)

func TestRoutingToServiceInDifferentNamespaceWithoutSpecifyingNamepsaceFails(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// set up infrastructure
	listenerPort := 6000
	serviceOneHTTPPort := 6005
	serviceOneGRPCPort := 6006

	serviceOneName := randomName("service", 16)
	serviceOneResponseCode := 200
	gatewayName := randomName("gw", 16)
	routeName := randomName("route", 16)
	fooHostName := "test.foo"
	path := "/"

	clusterConfig := &libtopology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			AllowHTTPAnyway:        true,
		},
		Ports: []int{
			listenerPort,
			serviceOneHTTPPort,
			serviceOneGRPCPort,
		},
		ApplyDefaultProxySettings: true,
	}

	cluster, _, _ := libtopology.NewCluster(t, clusterConfig)
	client := cluster.Agents[0].GetClient()

	gwNamespace := getNamespace()
	if gwNamespace != "" {
		ns := &api.Namespace{Name: gwNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	svcNamespace := getNamespace()
	if svcNamespace != "" {
		ns := &api.Namespace{Name: svcNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}
	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		Name:      serviceOneName,
		ID:        serviceOneName,
		HTTPPort:  serviceOneHTTPPort,
		GRPCPort:  serviceOneGRPCPort,
		Namespace: svcNamespace,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-server-default-params", fmt.Sprintf("status=%d", serviceOneResponseCode),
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

	apiGateway := &api.APIGatewayConfigEntry{
		Kind: "api-gateway",
		Name: gatewayName,
		Listeners: []api.APIGatewayListener{
			{
				Name:     "listener",
				Port:     listenerPort,
				Protocol: "http",
			},
		},
		Namespace: gwNamespace,
	}

	// route in the default namespace
	route := &api.HTTPRouteConfigEntry{
		Kind: api.HTTPRoute,
		Name: routeName,
		Parents: []api.ResourceReference{
			{
				Kind: api.APIGateway,
				Name: gatewayName,
			},
		},
		Hostnames: []string{
			fooHostName,
		},
		Rules: []api.HTTPRouteRule{
			{
				Services: []api.HTTPService{
					{
						Name: serviceOneName,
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
		Name:      gatewayName,
		Kind:      "api",
		Namespace: gwNamespace,
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, cluster.Agents[0], listenerPort)
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayName, &api.QueryOptions{Namespace: gwNamespace})

	// make sure config entries have been properly created
	checkGatewayConfigEntry(t, client, gatewayName, gwNamespace)
	checkHTTPRouteConfigEntryWithoutBindStatus(t, client, routeName, "")

	// gateway resolves routes
	gatewayPort, err := gatewayService.GetPort(listenerPort)
	require.NoError(t, err)

	// check that hitting endpoint should error
	checkRouteError(t, "localhost", gatewayPort, "", map[string]string{
		"Host": fooHostName,
	}, "")
}

func TestHTTPRouteNormalizingNamespaces(t *testing.T) {
	t.Skip("TODO: NET-3410 will fix this as it currently fails")
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// infrastructure set up
	listenerPort := 6000
	serviceHTTPPort := 6005
	serviceGRPCPort := 6006

	serviceName := randomName("service", 16)
	serviceResponseCode := 200
	gatewayName := randomName("gw", 16)
	routeName := randomName("route", 16)
	fooHostName := "test.foo"
	path := "/"

	clusterConfig := &libtopology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			AllowHTTPAnyway:        true,
		},
		Ports: []int{
			listenerPort,
			serviceHTTPPort,
			serviceGRPCPort,
		},
		ApplyDefaultProxySettings: true,
	}

	cluster, _, _ := libtopology.NewCluster(t, clusterConfig)
	client := cluster.Agents[0].GetClient()

	namespace := getNamespace()
	if namespace != "" {
		ns := &api.Namespace{Name: namespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		Name:      serviceName,
		ID:        serviceName,
		HTTPPort:  serviceHTTPPort,
		GRPCPort:  serviceGRPCPort,
		Namespace: namespace,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-server-default-params", fmt.Sprintf("status=%d", serviceResponseCode),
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

	apiGateway := &api.APIGatewayConfigEntry{
		Kind: "api-gateway",
		Name: gatewayName,
		Listeners: []api.APIGatewayListener{
			{
				Name:     "listener",
				Port:     listenerPort,
				Protocol: "http",
			},
		},
		Namespace: namespace,
	}

	route := &api.HTTPRouteConfigEntry{
		Kind:      api.HTTPRoute,
		Name:      routeName,
		Namespace: namespace,
		Parents: []api.ResourceReference{
			{
				Kind: api.APIGateway,
				Name: gatewayName,
			},
		},
		Hostnames: []string{
			fooHostName,
		},
		Rules: []api.HTTPRouteRule{
			{
				Services: []api.HTTPService{
					{
						Name: serviceName,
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
		Name:      gatewayName,
		Kind:      "api",
		Namespace: namespace,
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, cluster.Agents[0], listenerPort)
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayName, &api.QueryOptions{Namespace: namespace})

	// make sure config entries have been properly created
	checkGatewayConfigEntry(t, client, gatewayName, namespace)
	checkHTTPRouteConfigEntry(t, client, routeName, namespace)

	// gateway resolves routes
	gatewayPort, err := gatewayService.GetPort(listenerPort)
	require.NoError(t, err)

	// hit service 1 by hitting root path
	checkRoute(t, gatewayPort, "", map[string]string{
		"Host": fooHostName,
	}, checkOptions{debug: false, statusCode: serviceResponseCode, testName: "can hit service when namespaces are normalized"})
}

func TestHTTPRoutePathRewriteWithMultipleNamespaces(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// infrastructure set up
	listenerPort := 6009
	fooServiceHTTPPort := 6010
	fooServiceGRPCPort := 6011
	barServiceHTTPPort := 6012
	barServiceGRPCPort := 6013

	fooName := randomName("foo", 16)
	barName := randomName("bar", 16)
	gatewayName := randomName("gw", 16)
	invalidRouteName := randomName("route", 16)
	validRouteName := randomName("route", 16)

	fooHostName := "test.foo"

	// create cluster
	clusterConfig := &libtopology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			AllowHTTPAnyway:        true,
		},
		Ports: []int{
			listenerPort,
			fooServiceHTTPPort,
			fooServiceGRPCPort,
			barServiceHTTPPort,
			barServiceGRPCPort,
		},
		ApplyDefaultProxySettings: true,
	}
	cluster, _, _ := libtopology.NewCluster(t, clusterConfig)
	client := cluster.Agents[0].GetClient()

	fooStatusCode := 400
	barStatusCode := 201
	fooPath := "/v1/foo"
	barPath := "/v1/bar"
	fooUnrewritten := "/foo"
	barUnrewritten := "/bar"

	gwNamespace := getNamespace()
	if gwNamespace != "" {
		ns := &api.Namespace{Name: gwNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	barNamespace := getNamespace()
	if barNamespace != "" {
		ns := &api.Namespace{Name: barNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	fooNamespace := getNamespace()
	if fooNamespace != "" {
		ns := &api.Namespace{Name: fooNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		Name:      fooName,
		ID:        fooName,
		HTTPPort:  fooServiceHTTPPort,
		GRPCPort:  fooServiceGRPCPort,
		Namespace: fooNamespace,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", fooPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", fooStatusCode),
	)

	require.NoError(t, err)

	_, _, err = libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		Name:      barName,
		ID:        barName,
		HTTPPort:  barServiceHTTPPort,
		GRPCPort:  barServiceGRPCPort,
		Namespace: barNamespace,
	},
		"-echo-debug-path", barPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", barStatusCode),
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
		Namespace: gwNamespace,
	}

	fooRoute := &api.HTTPRouteConfigEntry{
		Kind: api.HTTPRoute,
		Name: invalidRouteName,
		Parents: []api.ResourceReference{
			{
				Kind:      api.APIGateway,
				Name:      gatewayName,
				Namespace: gwNamespace,
			},
		},
		Hostnames: []string{
			fooHostName,
		},
		Namespace: gwNamespace,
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
						Namespace: fooNamespace,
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
				Kind:      api.APIGateway,
				Name:      gatewayName,
				Namespace: gwNamespace,
			},
		},
		Hostnames: []string{
			fooHostName,
		},
		Namespace: gwNamespace,
		Rules: []api.HTTPRouteRule{
			{
				Filters: api.HTTPFilters{
					URLRewrite: &api.URLRewrite{
						Path: barPath,
					},
				},
				Services: []api.HTTPService{
					{
						Name:      barName,
						Namespace: barNamespace,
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
	require.NoError(t, cluster.ConfigEntryWrite(fooRoute))
	require.NoError(t, cluster.ConfigEntryWrite(barRoute))

	// create gateway service
	gwCfg := libservice.GatewayConfig{
		Name:      gatewayName,
		Kind:      "api",
		Namespace: gwNamespace,
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, cluster.Agents[0], listenerPort)

	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayName, &api.QueryOptions{Namespace: gwNamespace})

	// make sure config entries have been properly created
	checkGatewayConfigEntry(t, client, gatewayName, gwNamespace)
	// checkHTTPRouteConfigEntry(t, client, invalidRouteName, gwNamespace)
	checkHTTPRouteConfigEntry(t, client, validRouteName, gwNamespace)

	gatewayPort, err := gatewayService.GetPort(listenerPort)
	require.NoError(t, err)

	// NOTE: Hitting the debug path code overrides default expected value
	debugExpectedStatusCode := 200

	// hit foo, making sure path is being rewritten by hitting the debug page
	checkRoute(t, gatewayPort, fooUnrewritten, map[string]string{
		"Host": fooHostName,
	}, checkOptions{debug: true, statusCode: debugExpectedStatusCode, testName: "foo service unrewritten"})

	// make sure foo is being sent to proper service
	checkRoute(t, gatewayPort, fooUnrewritten+"/foo", map[string]string{
		"Host": fooHostName,
	}, checkOptions{debug: false, statusCode: fooStatusCode, testName: "foo service rewritten"})

	// hit bar, making sure its been rewritten
	checkRoute(t, gatewayPort, barUnrewritten, map[string]string{
		"Host": fooHostName,
	}, checkOptions{debug: true, statusCode: debugExpectedStatusCode, testName: "bar service unrewritten"})

	// hit bar, making sure its being sent to the proper service
	checkRoute(t, gatewayPort, barUnrewritten+"/bar", map[string]string{
		"Host": fooHostName,
	}, checkOptions{debug: false, statusCode: barStatusCode, testName: "bar service rewritten"})
}

func TestHTTPRouteParentRefChangeWithMultipleNamespaces(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// infrastructure set up
	address := "localhost"

	listenerOnePort := 6000
	listenerTwoPort := 6001
	serviceHTTPPort := 6016
	serviceGRPCPort := 6017

	serviceName := randomName("service", 16)
	gatewayOneName := randomName("gw1", 16)
	gatewayTwoName := randomName("gw2", 16)
	routeName := randomName("route", 16)

	fooHostName := "test.foo"
	exampleHostName := "test.example"

	// create cluster and service
	clusterConfig := &libtopology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			AllowHTTPAnyway:        true,
		},
		Ports: []int{
			listenerOnePort,
			listenerTwoPort,
			serviceHTTPPort,
			serviceGRPCPort,
		},
		ApplyDefaultProxySettings: true,
	}

	cluster, _, _ := libtopology.NewCluster(t, clusterConfig)
	client := cluster.Agents[0].GetClient()

	// create a namespace for each gateway and one for the service
	gwOneNamespace := getNamespace()
	if gwOneNamespace != "" {
		ns := &api.Namespace{Name: gwOneNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	routeNS := getNamespace()
	if routeNS != "" {
		ns := &api.Namespace{Name: routeNS}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	gwTwoNamespace := getNamespace()
	if gwTwoNamespace != "" {
		ns := &api.Namespace{Name: gwTwoNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	serviceNamespace := getNamespace()
	if serviceNamespace != "" {
		ns := &api.Namespace{Name: serviceNamespace}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}

	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		Name:      serviceName,
		ID:        serviceName,
		HTTPPort:  serviceHTTPPort,
		GRPCPort:  serviceGRPCPort,
		Namespace: serviceNamespace,
	})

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

	// create gateway config entry
	gatewayOne := &api.APIGatewayConfigEntry{
		Kind: "api-gateway",
		Name: gatewayOneName,
		Listeners: []api.APIGatewayListener{
			{
				Name:     "listener",
				Port:     listenerOnePort,
				Protocol: "http",
				Hostname: fooHostName,
			},
		},
		Namespace: gwOneNamespace,
	}
	require.NoError(t, cluster.ConfigEntryWrite(gatewayOne))
	require.Eventually(t, func() bool {
		entry, _, err := client.ConfigEntries().Get(api.APIGateway, gatewayOneName, &api.QueryOptions{Namespace: gwOneNamespace})
		assert.NoError(t, err)
		if entry == nil {
			return false
		}
		apiEntry := entry.(*api.APIGatewayConfigEntry)
		t.Log(entry)
		return isAccepted(apiEntry.Status.Conditions)
	}, time.Second*10, time.Second*1)

	// create gateway service
	gwOneCfg := libservice.GatewayConfig{
		Name:      gatewayOneName,
		Kind:      "api",
		Namespace: gwOneNamespace,
	}
	gatewayOneService, err := libservice.NewGatewayService(context.Background(), gwOneCfg, cluster.Agents[0], listenerOnePort)
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayOneName, &api.QueryOptions{Namespace: gwOneNamespace})

	// create gateway config entry
	gatewayTwo := &api.APIGatewayConfigEntry{
		Kind: "api-gateway",
		Name: gatewayTwoName,
		Listeners: []api.APIGatewayListener{
			{
				Name:     "listener",
				Port:     listenerTwoPort,
				Protocol: "http",
				Hostname: exampleHostName,
			},
		},
		Namespace: gwTwoNamespace,
	}

	require.NoError(t, cluster.ConfigEntryWrite(gatewayTwo))

	require.Eventually(t, func() bool {
		entry, _, err := client.ConfigEntries().Get(api.APIGateway, gatewayTwoName, &api.QueryOptions{Namespace: gwTwoNamespace})
		assert.NoError(t, err)
		if entry == nil {
			return false
		}
		apiEntry := entry.(*api.APIGatewayConfigEntry)
		t.Log(entry)
		return isAccepted(apiEntry.Status.Conditions)
	}, time.Second*10, time.Second*1)

	// create gateway service
	gwTwoCfg := libservice.GatewayConfig{
		Name:      gatewayTwoName,
		Kind:      "api",
		Namespace: gwTwoNamespace,
	}
	gatewayTwoService, err := libservice.NewGatewayService(context.Background(), gwTwoCfg, cluster.Agents[0], listenerTwoPort)
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayTwoName, &api.QueryOptions{Namespace: gwTwoNamespace})

	// create route to service, targeting first gateway
	route := &api.HTTPRouteConfigEntry{
		Kind: api.HTTPRoute,
		Name: routeName,
		Parents: []api.ResourceReference{
			{
				Kind:      api.APIGateway,
				Name:      gatewayOneName,
				Namespace: gwOneNamespace,
			},
		},
		Hostnames: []string{
			fooHostName,
			exampleHostName,
		},
		Namespace: routeNS,
		Rules: []api.HTTPRouteRule{
			{
				Services: []api.HTTPService{
					{
						Name:      serviceName,
						Namespace: serviceNamespace,
					},
				},
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: "/",
						},
					},
				},
			},
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(route))

	require.Eventually(t, func() bool {
		entry, _, err := client.ConfigEntries().Get(api.HTTPRoute, routeName, &api.QueryOptions{Namespace: routeNS})
		assert.NoError(t, err)
		if entry == nil {
			return false
		}

		apiEntry := entry.(*api.HTTPRouteConfigEntry)
		t.Log(entry)

		// check if bound only to correct gateway
		return len(apiEntry.Parents) == 1 &&
			apiEntry.Parents[0].Name == gatewayOneName &&
			isBound(apiEntry.Status.Conditions)
	}, time.Second*10, time.Second*1)

	// fetch gateway listener ports
	gatewayOnePort, err := gatewayOneService.GetPort(listenerOnePort)

	assert.NoError(t, err)

	gatewayTwoPort, err := gatewayTwoService.GetPort(listenerTwoPort)

	assert.NoError(t, err)

	// hit service by requesting root path
	checkRoute(t, gatewayOnePort, "", map[string]string{
		"Host": fooHostName,
	}, checkOptions{debug: false, statusCode: 200, testName: "success on gateway one"})

	// check that second gateway does not resolve service
	checkRouteError(t, address, gatewayTwoPort, "", map[string]string{
		"Host": exampleHostName,
	}, "")

	// swtich route target to second gateway
	route.Parents = []api.ResourceReference{
		{
			Kind:      api.APIGateway,
			Name:      gatewayTwoName,
			Namespace: gwTwoNamespace,
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(route))

	require.Eventually(t, func() bool {
		entry, _, err := client.ConfigEntries().Get(api.HTTPRoute, routeName, &api.QueryOptions{Namespace: routeNS})
		assert.NoError(t, err)
		if entry == nil {
			return false
		}

		apiEntry := entry.(*api.HTTPRouteConfigEntry)
		t.Log(apiEntry)
		t.Logf("%#v", apiEntry)

		// check if bound only to correct gateway
		return len(apiEntry.Parents) == 1 &&
			apiEntry.Parents[0].Name == gatewayTwoName &&
			isBound(apiEntry.Status.Conditions)
	}, time.Second*10, time.Second*1)

	// hit service by requesting root path on other gateway with different hostname
	checkRoute(t, gatewayTwoPort, "", map[string]string{
		"Host": exampleHostName,
	}, checkOptions{debug: false, statusCode: 200, testName: "success on gateway two"})

	// check that first gateway has stopped resolving service
	checkRouteError(t, address, gatewayOnePort, "", map[string]string{
		"Host": fooHostName,
	}, "")
}
