//go:build consulent
// +build consulent

package gateways

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/go-jose/go-jose/v3/jwt"
	"github.com/hashicorp/consul/api"
	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libservice "github.com/hashicorp/consul/test/integration/consul-container/libs/service"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
	libutils "github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAPIGateway_JWT(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// infrastructure set up
	listenerPort := 6000
	serviceHTTPPort := 6001
	serviceGRPCPort := 6002

	serviceName := randomName("service", 16)
	gatewayName := randomName("gw", 16)
	protectedRouteName := randomName("route", 16)
	protectedPath := "/jwtprotected"
	role := "admin"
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
			serviceGRPCPort,
			serviceHTTPPort,
		},
		ApplyDefaultProxySettings: true,
	}

	cluster, _, _ := libtopology.NewCluster(t, clusterConfig)
	client := cluster.Agents[0].GetClient()

	namespace := getOrCreateNamespace(t, client)

	_, _, err := libservice.CreateAndRegisterStaticServerAndSidecar(cluster.Agents[0], &libservice.ServiceOpts{
		ID:        serviceName,
		Name:      serviceName,
		Namespace: namespace,
		HTTPPort:  serviceHTTPPort,
		GRPCPort:  serviceGRPCPort,
	},
		// customizes response code so we can distinguish between which service is responding
		"-echo-debug-path", protectedPath,
		"-echo-server-default-params", fmt.Sprintf("status=%d", statusCode),
	)
	require.NoError(t, err)
	require.NoError(t, err)

	// write config entries
	proxyDefaults := &api.ProxyConfigEntry{
		Kind: api.ProxyDefaults,
		Name: api.ProxyConfigGlobal,
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}

	serviceIntention := &api.ServiceIntentionsConfigEntry{
		Kind:      api.ServiceIntentions,
		Name:      serviceName,
		Partition: "",
		Namespace: namespace,
		Sources: []*api.SourceIntention{
			{
				Name: gatewayName,
				Permissions: []*api.IntentionPermission{
					{
						Action: "allow",
						HTTP: &api.IntentionHTTPPermission{
							PathPrefix: "/" + protectedPath,
						},
					},
				},
			},
		},
		JWT: &api.IntentionJWTRequirement{
			Providers: []*api.IntentionJWTProvider{
				{
					Name: "local",
					VerifyClaims: []*api.IntentionJWTClaimVerification{
						{
							Path:  []string{"role"},
							Value: role,
						},
					},
				},
			},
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
				Name:     "listener",
				Port:     listenerPort,
				Protocol: "http",
				Default: &api.APIGatewayPolicy{
					JWT: &api.APIGatewayJWTRequirement{
						Providers: []*api.APIGatewayJWTProvider{
							{
								Name: "local",
							},
						},
					},
				},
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
				Kind:      api.APIGateway,
				Name:      gatewayName,
				Namespace: namespace,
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
							},
						},
					},
				},
				Services: []api.HTTPService{
					{
						Name:      serviceName,
						Namespace: namespace,
						Filters: api.HTTPFilters{
							JWT: &api.JWTFilter{
								Providers: []*api.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*api.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: role,
											},
										},
									},
								},
							},
						},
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

	require.NoError(t, cluster.ConfigEntryWrite(jwtProvider))
	require.NoError(t, cluster.ConfigEntryWrite(serviceIntention))

	require.NoError(t, cluster.ConfigEntryWrite(apiGateway))

	require.NoError(t, cluster.ConfigEntryWrite(protectedRoute))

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
	checkGatewayConfigEntry(t, client, gatewayName, &api.QueryOptions{Namespace: namespace})
	t.Log("checking routes")
	checkHTTPRouteConfigEntry(t, client, protectedRouteName, &api.QueryOptions{Namespace: namespace})

	// gateway resolves routes
	gatewayPort, err := gatewayService.GetPort(listenerPort)
	require.NoError(t, err)
	fmt.Println("Gateway Port: ", gatewayPort)

	//// hit open service by hitting root path
	simpletoken := makeJWT(t, priv, claims, testClaimPayload{})
	adminToken := makeJWT(t, priv, claims, testClaimPayload{Role: "admin"})

	// hit protected route
	checkRoute(t, gatewayPort, protectedPath, map[string]string{
		"Host": "test.foo",
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "protected path should fail with no jwt"})

	checkRoute(t, gatewayPort, protectedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", simpletoken),
	}, checkOptions{debug: false, expectedBody: "RBAC: access denied", statusCode: 403, testName: "protected path should fail with simple jwt"})

	fmt.Println(adminToken)

	checkRoute(t, gatewayPort, protectedPath, map[string]string{
		"Host":          "test.foo",
		"Authorization": fmt.Sprintf("Bearer %s", adminToken),
	}, checkOptions{
		debug: false, statusCode: 200, testName: "protected path should pass with jwt"})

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
