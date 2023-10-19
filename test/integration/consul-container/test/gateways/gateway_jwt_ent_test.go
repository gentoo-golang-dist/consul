//go:build consulent

package gateways

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v3/jwt"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"

	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
	libutils "github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
)

func TestAPIGateway_JWT(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// infrastructure set up
	// no jwt config
	listenerPort := 6000
	serviceHTTPPort := 6001
	serviceGRPCPort := 6002

	// demonstrating override/default interaction with routes
	listenerPort2 := 6005
	openServiceHTTPPort := 6003
	openServiceGRPCPort := 6004
	serviceOtherNSHTTPPort := 6006
	serviceOtherNSGRPCPort := 6007
	weightedOneHTTPPort := 6008
	weightedOneGRPCPort := 6009
	weightedTwoHTTPPort := 6010
	weightedTwoGRPCPort := 6011

	// service names
	protectedService := randomName("protected", 16)
	protectedServiceOtherNS := randomName("protected", 16)
	openService := randomName("open", 16)
	weightedOneService := randomName("weighted", 16)
	weightedTwoService := randomName("weighted", 16)
	gatewayName := randomName("gw", 16)

	// route names
	protectedRouteName := randomName("protectedroute", 16)
	openRouteName := randomName("openroute", 16)
	routeUsingDefaultsName := randomName("defaults", 16)
	weightedRouteName := randomName("weighted", 16)
	weightedRouteNameFilterOnRule := randomName("weightedonrule", 16)
	jwtOnlyRouteName := randomName("jwtonly", 16)

	// paths
	protectedPath := "/jwtprotected"
	openPath := "/"
	weightedPath := "/weighted"
	weightedRulePath := "/weightedrule"

	// roles + status code
	adminRole := "admin"
	userRole := "user"
	statusCode := 200

	jwks, priv := makeJWKS(t)
	claims := makeTestClaims("local", "test.foo")

	clusterConfig := &libtopology.ClusterConfig{
		NumServers: 1,
		NumClients: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:             "dc1",
			InjectAutoEncryption:   true,
			InjectGossipEncryption: true,
			AllowHTTPAnyway:        true,
		},
		ExposedPorts: []int{
			listenerPort,
			listenerPort2,
			serviceGRPCPort,
			serviceHTTPPort,
			openServiceGRPCPort,
			openServiceHTTPPort,
			serviceOtherNSHTTPPort,
			serviceOtherNSGRPCPort,
			weightedOneHTTPPort,
			weightedOneGRPCPort,
			weightedTwoHTTPPort,
			weightedTwoGRPCPort,
		},
		ApplyDefaultProxySettings: true,
	}

	cluster, _, _ := libtopology.NewCluster(t, clusterConfig)
	client := cluster.Agents[0].GetClient()

	namespace := getOrCreateNamespace(t, client)
	otherNS := getOrCreateNamespace(t, client)

	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		ID:        protectedService,
		Name:      protectedService,
		Namespace: namespace,
		HTTPPort:  serviceHTTPPort,
		GRPCPort:  serviceGRPCPort,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", protectedPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", statusCode),
	)
	require.NoError(t, err)

	_, _, err = libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		ID:        openService,
		Name:      openService,
		Namespace: namespace,
		HTTPPort:  openServiceHTTPPort,
		GRPCPort:  openServiceGRPCPort,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", protectedPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", statusCode),
	)
	require.NoError(t, err)

	_, _, err = libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		ID:        weightedOneService,
		Name:      weightedOneService,
		Namespace: namespace,
		HTTPPort:  weightedOneHTTPPort,
		GRPCPort:  weightedOneGRPCPort,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", weightedPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", statusCode),
	)
	require.NoError(t, err)

	_, _, err = libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		ID:        weightedTwoService,
		Name:      weightedTwoService,
		Namespace: namespace,
		HTTPPort:  weightedTwoHTTPPort,
		GRPCPort:  weightedTwoGRPCPort,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", weightedPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", statusCode),
	)
	require.NoError(t, err)

	_, _, err = libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		ID:        protectedServiceOtherNS,
		Name:      protectedServiceOtherNS,
		Namespace: otherNS,
		HTTPPort:  serviceOtherNSHTTPPort,
		GRPCPort:  serviceOtherNSGRPCPort,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", protectedPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", statusCode),
	)
	require.NoError(t, err)

	// write config entries
	proxyDefaults := &api.ProxyConfigEntry{
		Kind: api.ProxyDefaults,
		Name: api.ProxyConfigGlobal,
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(proxyDefaults))

	jwtProvider := &api.JWTProviderConfigEntry{
		Name:   "local",
		Kind:   "jwt-provider",
		Issuer: "local",
		JSONWebKeySet: &api.JSONWebKeySet{
			Local: &api.LocalJWKS{
				JWKS: base64.StdEncoding.EncodeToString([]byte(jwks)),
			},
		},
	}

	apiGateway := &api.APIGatewayConfigEntry{
		Kind: "api-gateway",
		Name: gatewayName,
		Listeners: []api.APIGatewayListener{
			{
				Name:     "listener-1",
				Port:     listenerPort,
				Protocol: "http",
				Override: &api.APIGatewayPolicy{
					JWT: &api.APIGatewayJWTRequirement{
						Providers: []*api.APIGatewayJWTProvider{
							{
								Name: "local",
							},
						},
					},
				},

				Default: &api.APIGatewayPolicy{
					JWT: &api.APIGatewayJWTRequirement{
						Providers: []*api.APIGatewayJWTProvider{
							{
								Name: "local",
								VerifyClaims: []*api.APIGatewayJWTClaimVerification{
									{
										Path:  []string{"role"},
										Value: userRole,
									},
								},
							},
						},
					},
				},
			},
			{
				Name:     "listener-2",
				Port:     listenerPort2,
				Protocol: "http",
			},
		},
		Namespace: namespace,
	}

	protectedRoute := &api.HTTPRouteConfigEntry{
		Kind:      api.HTTPRoute,
		Name:      protectedRouteName,
		Namespace: namespace,
		Parents: []api.ResourceReference{
			{
				Kind:        api.APIGateway,
				Name:        gatewayName,
				Namespace:   namespace,
				SectionName: "listener-1",
			},
		},
		Hostnames: []string{
			"test.foo",
			"test.example",
		},
		Rules: []api.HTTPRouteRule{
			{
				Filters: api.HTTPFilters{
					JWT: &api.JWTFilter{
						Providers: []*api.APIGatewayJWTProvider{
							{
								Name: "local",
								VerifyClaims: []*api.APIGatewayJWTClaimVerification{
									{
										Path:  []string{"role"},
										Value: adminRole,
									},
								},
							},
						},
					},
				},
				Services: []api.HTTPService{
					{
						Name:      protectedService,
						Namespace: namespace,
					},
				},
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: protectedPath,
						},
					},
				},
			},
		},
	}

	routeUsingJWTDefaults := &api.HTTPRouteConfigEntry{
		Kind:      api.HTTPRoute,
		Name:      routeUsingDefaultsName,
		Namespace: otherNS,
		Parents: []api.ResourceReference{
			{
				Kind:        api.APIGateway,
				Name:        gatewayName,
				Namespace:   namespace,
				SectionName: "listener-1",
			},
		},
		Hostnames: []string{
			"test.foo",
			"test.example",
		},
		Rules: []api.HTTPRouteRule{
			{
				Services: []api.HTTPService{
					{
						Name:      protectedServiceOtherNS,
						Namespace: otherNS,
					},
				},
			},
		},
	}

	weightedRoute := &api.HTTPRouteConfigEntry{
		Kind:      api.HTTPRoute,
		Name:      weightedRouteName,
		Namespace: namespace,
		Parents: []api.ResourceReference{
			{
				Kind:        api.APIGateway,
				Name:        gatewayName,
				Namespace:   namespace,
				SectionName: "listener-1",
			},
		},
		Hostnames: []string{
			"test.foo",
			"test.example",
		},
		Rules: []api.HTTPRouteRule{
			{
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: weightedPath,
						},
					},
				},
				Services: []api.HTTPService{
					{
						Name:      weightedOneService,
						Namespace: namespace,
						Filters: api.HTTPFilters{
							JWT: &api.JWTFilter{
								Providers: []*api.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*api.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: adminRole,
											},
										},
									},
								},
							},
						},
					},
					{
						Name:      weightedTwoService,
						Namespace: namespace,
						Filters: api.HTTPFilters{
							JWT: &api.JWTFilter{
								Providers: []*api.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*api.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: adminRole,
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	weightedFilterOnRuleRoute := &api.HTTPRouteConfigEntry{
		Kind:      api.HTTPRoute,
		Name:      weightedRouteNameFilterOnRule,
		Namespace: namespace,
		Parents: []api.ResourceReference{
			{
				Kind:        api.APIGateway,
				Name:        gatewayName,
				Namespace:   namespace,
				SectionName: "listener-1",
			},
		},
		Hostnames: []string{
			"test.foo",
			"test.example",
		},
		Rules: []api.HTTPRouteRule{
			{
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: weightedRulePath,
						},
					},
				},
				Filters: api.HTTPFilters{
					JWT: &api.JWTFilter{
						Providers: []*api.APIGatewayJWTProvider{
							{
								Name: "local",
								VerifyClaims: []*api.APIGatewayJWTClaimVerification{
									{
										Path:  []string{"role"},
										Value: adminRole,
									},
								},
							},
						},
					},
				},
				Services: []api.HTTPService{
					{
						Name:      weightedOneService,
						Namespace: namespace,
					},
					{
						Name:      weightedTwoService,
						Namespace: namespace,
					},
				},
			},
		},
	}

	jwtOnlyRoute := &api.HTTPRouteConfigEntry{
		Kind:      api.HTTPRoute,
		Name:      jwtOnlyRouteName,
		Namespace: namespace,
		Parents: []api.ResourceReference{
			{
				Kind:        api.APIGateway,
				Name:        gatewayName,
				Namespace:   namespace,
				SectionName: "listener-2",
			},
		},
		Hostnames: []string{
			"test.foo",
			"test.example",
		},
		Rules: []api.HTTPRouteRule{
			{
				Filters: api.HTTPFilters{
					JWT: &api.JWTFilter{
						Providers: []*api.APIGatewayJWTProvider{
							{
								Name: "local",
								VerifyClaims: []*api.APIGatewayJWTClaimVerification{
									{
										Path:  []string{"role"},
										Value: adminRole,
									},
								},
							},
						},
					},
				},
				Services: []api.HTTPService{
					{
						Name:      protectedService,
						Namespace: namespace,
					},
				},
				Matches: []api.HTTPMatch{
					{
						Path: api.HTTPPathMatch{
							Match: api.HTTPPathMatchPrefix,
							Value: protectedPath,
						},
					},
				},
			},
		},
	}

	openRoute := &api.HTTPRouteConfigEntry{
		Kind:      api.HTTPRoute,
		Name:      openRouteName,
		Namespace: namespace,
		Parents: []api.ResourceReference{
			{
				Kind:        api.APIGateway,
				Name:        gatewayName,
				Namespace:   namespace,
				SectionName: "listener-2",
			},
		},
		Hostnames: []string{
			"test.foo",
			"test.example",
		},
		Rules: []api.HTTPRouteRule{
			{
				Services: []api.HTTPService{
					{
						Name:      openService,
						Namespace: namespace,
					},
				},
			},
		},
	}

	require.NoError(t, cluster.ConfigEntryWrite(jwtProvider))

	require.NoError(t, cluster.ConfigEntryWrite(apiGateway))

	require.NoError(t, cluster.ConfigEntryWrite(protectedRoute))
	require.NoError(t, cluster.ConfigEntryWrite(weightedRoute))
	require.NoError(t, cluster.ConfigEntryWrite(weightedFilterOnRuleRoute))
	require.NoError(t, cluster.ConfigEntryWrite(openRoute))
	require.NoError(t, cluster.ConfigEntryWrite(routeUsingJWTDefaults))
	require.NoError(t, cluster.ConfigEntryWrite(jwtOnlyRoute))

	// create gateway service
	gwCfg := libservice.GatewayConfig{
		Name:      gatewayName,
		Kind:      "api",
		Namespace: namespace,
	}
	gatewayService, err := libservice.NewGatewayService(context.Background(), gwCfg, cluster.Agents[0], listenerPort)
	require.NoError(t, err)

	gatewayService2, err := libservice.NewGatewayService(context.Background(), gwCfg, cluster.Agents[0], listenerPort2)
	require.NoError(t, err)
	libassert.CatalogServiceExists(t, client, gatewayName, &api.QueryOptions{Namespace: namespace})

	// make sure config entries have been properly created
	checkGatewayConfigEntry(t, client, gatewayName, &api.QueryOptions{Namespace: namespace})
	t.Log("checking routes")
	checkHTTPRouteConfigEntry(t, client, protectedRouteName, &api.QueryOptions{Namespace: namespace})
	checkHTTPRouteConfigEntry(t, client, openRouteName, &api.QueryOptions{Namespace: namespace})
	checkHTTPRouteConfigEntry(t, client, weightedRouteName, &api.QueryOptions{Namespace: namespace})
	checkHTTPRouteConfigEntry(t, client, weightedRouteNameFilterOnRule, &api.QueryOptions{Namespace: namespace})
	checkHTTPRouteConfigEntry(t, client, routeUsingDefaultsName, &api.QueryOptions{Namespace: otherNS})
	checkHTTPRouteConfigEntry(t, client, jwtOnlyRouteName, &api.QueryOptions{Namespace: namespace})

	// gateway resolves routes
	gatewayPort, err := gatewayService.GetPort(listenerPort)
	require.NoError(t, err)

	gatewayPort2, err := gatewayService2.GetPort(listenerPort2)
	require.NoError(t, err)
	fmt.Println("Gateway Port: ", gatewayPort)

	simpletoken := makeJWT(t, priv, claims, testClaimPayload{})
	adminToken := makeJWT(t, priv, claims, testClaimPayload{Role: adminRole})
	userToken := makeJWT(t, priv, claims, testClaimPayload{Role: userRole})

	// hit open service by hitting root path
	checkRoute(t, gatewayPort2, openPath, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, statusCode: 200, testName: "open path on listener 2 should pass with no jwt"})

	// hit jwt only route on listener 2
	checkRoute(t, gatewayPort2, protectedPath, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "jwt only route path on listener 1 should fail with no jwt"})

	checkRoute(t, gatewayPort2, protectedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", simpletoken),
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "jwt only route path on listener 1 should fail with simple jwt"})

	checkRoute(t, gatewayPort2, protectedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", adminToken),
	}, checkOptions{
		debug: false, statusCode: 200, testName: "jwt only route path on listener 1 should pass with admin role jwt",
	})

	// hit protected route
	checkRoute(t, gatewayPort, protectedPath, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "protected path on listener 1 should fail with no jwt"})

	checkRoute(t, gatewayPort, protectedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", simpletoken),
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "protected path on listener 1 should fail with simple jwt"})

	checkRoute(t, gatewayPort, protectedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", adminToken),
	}, checkOptions{
		debug: false, statusCode: 200, testName: "protected path on listener 1 should pass with admin role jwt",
	})

	// hit weighted services route
	checkRoute(t, gatewayPort, weightedPath, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "weighted path on listener 1 should fail with no jwt"})

	checkRoute(t, gatewayPort, weightedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", simpletoken),
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "weighted path on listener 1 should fail with simple jwt"})

	checkRoute(t, gatewayPort, weightedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", adminToken),
	}, checkOptions{
		debug: false, statusCode: 200, testName: "weighted on listener 1 path should pass with admin role jwt",
	})

	checkRoute(t, gatewayPort, weightedRulePath, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "weighted with rule on route path on listener 1 should fail with no jwt"})

	checkRoute(t, gatewayPort, weightedRulePath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", simpletoken),
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "weighted with rule on route path on listener 1 should fail with simple jwt"})

	checkRoute(t, gatewayPort, weightedRulePath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", adminToken),
	}, checkOptions{
		debug: false, statusCode: 200, testName: "weighted with rule on route on listener 1 path should pass with admin role jwt",
	})

	// hit the route using defaults
	checkRoute(t, gatewayPort, openPath, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "open path on listener 1 should fail with no jwt"})

	checkRoute(t, gatewayPort, openPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", simpletoken),
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "open path on listener 1 should fail with simple token from setttings in gateway listener default"})

	checkRoute(t, gatewayPort, openPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", userToken),
	}, checkOptions{debug: false, statusCode: 200, testName: "open path on listener 1 should pass with user role jwt"})
}

func makeJWKS(t *testing.T) (string, string) {
	pub, priv, err := libutils.GenerateKey()
	require.NoError(t, err)

	jwks, err := libutils.NewJWKS(pub)
	require.NoError(t, err)

	jwksJson, err := json.Marshal(jwks)
	require.NoError(t, err)

	return string(jwksJson), priv
}

type testClaimPayload struct {
	Role string `json:"role"`
}

func makeJWT(t *testing.T, priv string, claims jwt.Claims, payload testClaimPayload) string {
	jwt, err := libutils.SignJWT(priv, claims, payload)
	require.NoError(t, err)

	return jwt
}

func makeTestClaims(issuer, audience string) jwt.Claims {
	return jwt.Claims{
		Subject:   "r3qXcK2bix9eFECzsU3Sbmh0K16fatW6@clients",
		Audience:  jwt.Audience{audience},
		Issuer:    issuer,
		NotBefore: jwt.NewNumericDate(time.Now().Add(-5 * time.Second)),
		Expiry:    jwt.NewNumericDate(time.Now().Add(60 * time.Minute)),
	}
}
