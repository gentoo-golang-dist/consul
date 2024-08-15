//go:build consulent

package xds

import (
	"testing"

	testinf "github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
)

func getEnterpriseGoldenTestCases(t *testing.T) []goldenTestCase {
	cases := []goldenTestCase{
		{
			name:   "enterprise-mesh-gateway-partitioned",
			create: proxycfg.TestConfigSnapshotMeshGateway_Partitions,
		},
		{
			name: "enterprise-proxy-cross-partition-mgw",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, true, nil, nil)
			},
		},
	}

	cases = append(cases, getTrafficControlPeeringGoldenTestCases(true)...)
	cases = append(cases, getConnectProxyDiscoChainTests(true)...)
	cases = append(cases, getEnterpriseAPIGatewayGoldenTests()...)

	return cases
}

func getEnterpriseAPIGatewayGoldenTests() []goldenTestCase {
	return []goldenTestCase{
		{
			name: "enterprise-api-gateway-with-local-jwt-provider",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshotAPIGateway(t, "default", nil, func(entry *structs.APIGatewayConfigEntry, bound *structs.BoundAPIGatewayConfigEntry) {
					entry.Listeners = []structs.APIGatewayListener{
						{
							Name:     "listener",
							Protocol: structs.ListenerProtocolHTTP,
							Port:     8080,
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"user"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					}
					bound.Listeners = []structs.BoundAPIGatewayListener{
						{
							Name: "listener",
						},
					}
				}, nil, nil, []proxycfg.UpdateEvent{
					{
						CorrelationID: "jwt-provider",
						Result: &structs.IndexedConfigEntries{
							Entries: []structs.ConfigEntry{
								&structs.JWTProviderConfigEntry{
									Kind: structs.JWTProvider,
									Name: "local",
									JSONWebKeySet: &structs.JSONWebKeySet{
										Local: &structs.LocalJWKS{
											JWKS: "akljdflsakljdffklsajasd",
										},
									},
									Issuer: "local",
								},
							},
						},
					},
				})
			},
			alsoRunTestForV2: false,
		},
		{
			name: "enterprise-api-gateway-with-remote-jwt-provider",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshotAPIGateway(t, "default", nil, func(entry *structs.APIGatewayConfigEntry, bound *structs.BoundAPIGatewayConfigEntry) {
					entry.Listeners = []structs.APIGatewayListener{
						{
							Name:     "listener",
							Protocol: structs.ListenerProtocolHTTP,
							Port:     8080,
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"user"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					}
					bound.Listeners = []structs.BoundAPIGatewayListener{
						{
							Name: "listener",
						},
					}
				}, nil, nil, []proxycfg.UpdateEvent{
					{
						CorrelationID: "jwt-provider",
						Result: &structs.IndexedConfigEntries{
							Entries: []structs.ConfigEntry{
								&structs.JWTProviderConfigEntry{
									Kind: structs.JWTProvider,
									Name: "remote",
									JSONWebKeySet: &structs.JSONWebKeySet{
										Remote: &structs.RemoteJWKS{
											URI: "anotherplace.com:1234",
										},
									},
									Issuer: "remote",
								},
							},
						},
					},
				})
			},
			alsoRunTestForV2: false,
		},
	}
}
