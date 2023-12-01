//go:build consulent

package gateways

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/controller"
	"github.com/hashicorp/consul/agent/consul/fsm"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/structs"
)

func TestAPIGatewayControllerJWT(t *testing.T) {
	defaultMeta := acl.DefaultEnterpriseMeta()

	for name, tc := range map[string]struct {
		requests       []controller.Request
		initialEntries []structs.ConfigEntry
		finalEntries   []structs.ConfigEntry
		enqueued       []controller.Request
	}{
		"gateway-no-routes-with-jwt-configuration": {
			requests: []controller.Request{{
				Kind: structs.APIGateway,
				Name: "gateway",
				Meta: acl.DefaultEnterpriseMeta(),
			}},
			initialEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
				},
				&structs.JWTProviderConfigEntry{
					Kind:   structs.JWTProvider,
					Name:   "local",
					Issuer: "local",
				},
			},
			finalEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							gatewayAccepted(),
							resolvedRefs(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
						},
					},
				},
				&structs.BoundAPIGatewayConfigEntry{
					Kind:           structs.BoundAPIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.BoundAPIGatewayListener{
						{Name: "l1"},
					},
				},
			},
		},
		"gateway-no-routes-references-non-existent-jwt-provider": {
			requests: []controller.Request{{
				Kind: structs.APIGateway,
				Name: "gateway",
				Meta: acl.DefaultEnterpriseMeta(),
			}},
			initialEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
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
			finalEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							invalidJWTProviders(),
							invalidJWTProvider(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}, errors.New("listener referencing unknown JWT providers: local")),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}),
						},
					},
				},
				&structs.BoundAPIGatewayConfigEntry{
					Kind:           structs.BoundAPIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.BoundAPIGatewayListener{
						{Name: "l1"},
					},
				},
			},
		},
		"gateway-with-routes-with-jwt-configuration": {
			requests: []controller.Request{
				{
					Kind: structs.APIGateway,
					Name: "gateway",
					Meta: acl.DefaultEnterpriseMeta(),
				},
				{
					Kind: structs.HTTPRoute,
					Name: "http-route-one",
					Meta: acl.DefaultEnterpriseMeta(),
				},
			},
			initialEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name:     "l1",
							Port:     80,
							Protocol: "http",
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
						},
					},
				},
				&structs.JWTProviderConfigEntry{
					Kind:   structs.JWTProvider,
					Name:   "local",
					Issuer: "local",
				},

				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "http-upstream",
					EnterpriseMeta: *defaultMeta,
					Protocol:       "http",
				},
			},

			finalEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							gatewayAccepted(),
							resolvedRefs(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
							routeBound(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}),
						},
					},
				},
				&structs.BoundAPIGatewayConfigEntry{
					Kind:           structs.BoundAPIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.BoundAPIGatewayListener{
						{
							Name: "l1",
							Routes: []structs.ResourceReference{
								{
									Kind:           structs.HTTPRoute,
									Name:           "http-route-one",
									EnterpriseMeta: *defaultMeta,
								},
							},
						},
					},
					Services: structs.ServiceRouteReferences{
						structs.ServiceName{Name: "http-upstream", EnterpriseMeta: *defaultMeta}: []structs.ResourceReference{
							{
								Kind:           "http-route",
								Name:           "http-route-one",
								SectionName:    "",
								EnterpriseMeta: *defaultMeta,
							},
						},
					},
					RaftIndex: structs.RaftIndex{
						CreateIndex: 7,
						ModifyIndex: 9,
					},
				},
			},
		},
		"gateway-with-routes-with-jwt-missing-provider": {
			requests: []controller.Request{
				{
					Kind: structs.APIGateway,
					Name: "gateway",
					Meta: acl.DefaultEnterpriseMeta(),
				},
				{
					Kind: structs.HTTPRoute,
					Name: "http-route-one",
					Meta: acl.DefaultEnterpriseMeta(),
				},
			},
			initialEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name:     "l1",
							Port:     80,
							Protocol: "http",
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
						},
					},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "http-upstream",
					EnterpriseMeta: *defaultMeta,
					Protocol:       "http",
				},
			},
			finalEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							invalidJWTProviders(),
							invalidJWTProvider(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}, errors.New("listener referencing unknown JWT providers: local")),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}),
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.JWTProvider,
								Name:           "local",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("route referencing unknown JWT provider: 'local'")),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("failed to bind route to gateway gateway: gateway has not been accepted")),
						},
					},
				},
				&structs.BoundAPIGatewayConfigEntry{
					Kind:           structs.BoundAPIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.BoundAPIGatewayListener{
						{
							Name: "l1",
						},
					},
				},
			},
		},
		"gateway-with-routes-with-only-route-jwt-missing-provider": {
			requests: []controller.Request{
				{
					Kind: structs.APIGateway,
					Name: "gateway",
					Meta: acl.DefaultEnterpriseMeta(),
				},
				{
					Kind: structs.HTTPRoute,
					Name: "http-route-one",
					Meta: acl.DefaultEnterpriseMeta(),
				},
			},
			initialEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name:     "l1",
							Port:     80,
							Protocol: "http",
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "okta",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
						},
					},
				},
				&structs.JWTProviderConfigEntry{
					Kind:   structs.JWTProvider,
					Name:   "local",
					Issuer: "local",
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "http-upstream",
					EnterpriseMeta: *defaultMeta,
					Protocol:       "http",
				},
			},
			finalEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							gatewayAccepted(),
							resolvedRefs(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("failed to bind route http-route-one to gateway gateway with listener 'l1'")),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.JWTProvider,
								Name:           "okta",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("route referencing unknown JWT provider: 'okta'")),
						},
					},
				},
				&structs.BoundAPIGatewayConfigEntry{
					Kind:           structs.BoundAPIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.BoundAPIGatewayListener{
						{
							Name:   "l1",
							Routes: []structs.ResourceReference{},
						},
					},
					RaftIndex: structs.RaftIndex{
						CreateIndex: 7,
						ModifyIndex: 7,
					},
				},
			},
		},
		"gateway-with-routes-with-jwt-missing-provider-added-later": {
			requests: []controller.Request{
				{
					Kind: structs.APIGateway,
					Name: "gateway",
					Meta: acl.DefaultEnterpriseMeta(),
				},
				{
					Kind: structs.HTTPRoute,
					Name: "http-route-one",
					Meta: acl.DefaultEnterpriseMeta(),
				},
			},
			initialEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name:     "l1",
							Port:     80,
							Protocol: "http",
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							invalidJWTProviders(),
							invalidJWTProvider(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}, errors.New("listener referencing unknown JWT providers: local")),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}),
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.JWTProvider,
								Name:           "local",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("route referencing unknown JWT provider: 'local'")),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("failed to bind route to gateway gateway: gateway has not been accepted")),
						},
					},
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "http-upstream",
					EnterpriseMeta: *defaultMeta,
					Protocol:       "http",
				},
				&structs.JWTProviderConfigEntry{
					Kind:   structs.JWTProvider,
					Name:   "local",
					Issuer: "local",
				},
			},
			finalEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							gatewayAccepted(),
							resolvedRefs(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}),
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
							routeBound(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}),
						},
					},
				},
				&structs.BoundAPIGatewayConfigEntry{
					Kind:           structs.BoundAPIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.BoundAPIGatewayListener{
						{
							Name: "l1",
							Routes: []structs.ResourceReference{
								{
									Kind:           structs.HTTPRoute,
									Name:           "http-route-one",
									EnterpriseMeta: *defaultMeta,
								},
							},
						},
					},
					Services: structs.ServiceRouteReferences{
						structs.ServiceName{Name: "http-upstream", EnterpriseMeta: *defaultMeta}: []structs.ResourceReference{
							{
								Kind:           "http-route",
								Name:           "http-route-one",
								EnterpriseMeta: *defaultMeta,
							},
						},
					},
					RaftIndex: structs.RaftIndex{
						CreateIndex: 6,
						ModifyIndex: 8,
					},
				},
			},
		},
		"mixed-missing-and-valid-jwt-providers": {
			requests: []controller.Request{
				{
					Kind: structs.APIGateway,
					Name: "gateway",
					Meta: acl.DefaultEnterpriseMeta(),
				},
				{
					Kind: structs.HTTPRoute,
					Name: "http-route-one",
					Meta: acl.DefaultEnterpriseMeta(),
				},
			},
			initialEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name:     "l1",
							Port:     80,
							Protocol: "http",
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
										{
											Name:         "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
										{
											Name: "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "okta",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
						},
					},
				},
				&structs.JWTProviderConfigEntry{
					Kind:   structs.JWTProvider,
					Name:   "local",
					Issuer: "local",
				},
				&structs.ServiceConfigEntry{
					Kind:           structs.ServiceDefaults,
					Name:           "http-upstream",
					EnterpriseMeta: *defaultMeta,
					Protocol:       "http",
				},
			},
			finalEntries: []structs.ConfigEntry{
				&structs.APIGatewayConfigEntry{
					Kind:           structs.APIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.APIGatewayListener{
						{
							Name: "l1",
							Port: 80,
							Override: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name:         "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{},
										},
									},
								},
							},
							Default: &structs.APIGatewayPolicy{
								JWT: &structs.APIGatewayJWTRequirement{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "local",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"role"},
													Value: "admin",
												},
											},
										},
									},
								},
							},
						},
					},
					Status: structs.Status{
						Conditions: []structs.Condition{
							invalidJWTProviders(),
							invalidJWTProvider(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}, errors.New("listener referencing unknown JWT providers: okta")),
							gatewayListenerNoConflicts(structs.ResourceReference{
								Kind:        structs.APIGateway,
								Name:        "gateway",
								SectionName: "l1",
							}),
						},
					},
				},
				&structs.HTTPRouteConfigEntry{
					Kind:           structs.HTTPRoute,
					Name:           "http-route-one",
					EnterpriseMeta: *defaultMeta,
					Rules: []structs.HTTPRouteRule{{
						Filters: structs.HTTPFilters{
							JWT: &structs.JWTFilter{
								Providers: []*structs.APIGatewayJWTProvider{
									{
										Name: "local",
										VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
											{
												Path:  []string{"role"},
												Value: "superuser",
											},
										},
									},
								},
							},
						},
						Services: []structs.HTTPService{{
							Name: "http-upstream",
						}},
					}},
					Parents: []structs.ResourceReference{{
						Kind:           structs.APIGateway,
						SectionName:    "l1",
						Name:           "gateway",
						EnterpriseMeta: *defaultMeta,
					}},
					Status: structs.Status{
						Conditions: []structs.Condition{
							routeAccepted(),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.APIGateway,
								Name:           "gateway",
								SectionName:    "l1",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("failed to bind route to gateway gateway: gateway has not been accepted")),
							routeUnbound(structs.ResourceReference{
								Kind:           structs.JWTProvider,
								Name:           "okta",
								EnterpriseMeta: *defaultMeta,
							}, errors.New("route referencing unknown JWT provider: 'okta'")),
						},
					},
				},
				&structs.BoundAPIGatewayConfigEntry{
					Kind:           structs.BoundAPIGateway,
					Name:           "gateway",
					EnterpriseMeta: *defaultMeta,
					Listeners: []structs.BoundAPIGatewayListener{
						{
							Name: "l1",
						},
					},
				},
			},
		},
	} {

		tc := tc
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			publisher := stream.NewEventPublisher(1 * time.Millisecond)
			go publisher.Run(ctx)

			fsm := fsm.NewFromDeps(fsm.Deps{
				Logger: hclog.New(nil),
				NewStateStore: func() *state.Store {
					return state.NewStateStoreWithEventPublisher(nil, publisher)
				},
				Publisher:      publisher,
				StorageBackend: fsm.NullStorageBackend,
			})

			var index uint64
			updater := &Updater{
				UpdateWithStatus: func(entry structs.ControlledConfigEntry) error {
					index++
					store := fsm.State()
					_, err := store.EnsureConfigEntryWithStatusCAS(index, entry.GetRaftIndex().ModifyIndex, entry)
					return err
				},
				Update: func(entry structs.ConfigEntry) error {
					index++
					store := fsm.State()
					_, err := store.EnsureConfigEntryCAS(index, entry.GetRaftIndex().ModifyIndex, entry)
					return err
				},
				Delete: func(entry structs.ConfigEntry) error {
					index++
					store := fsm.State()
					_, err := store.DeleteConfigEntryCAS(index, entry.GetRaftIndex().ModifyIndex, entry)
					return err
				},
			}

			for _, entry := range tc.initialEntries {
				if controlled, ok := entry.(structs.ControlledConfigEntry); ok {
					require.NoError(t, updater.UpdateWithStatus(controlled))
					continue
				}
				err := updater.Update(entry)
				require.NoError(t, err)
			}

			controller := &noopController{
				triggers: make(map[controller.Request]struct{}),
			}
			reconciler := apiGatewayReconciler{
				fsm:        fsm,
				logger:     hclog.Default(),
				updater:    updater,
				controller: controller,
			}

			for _, req := range tc.requests {
				require.NoError(t, reconciler.Reconcile(ctx, req))
			}

			_, entries, err := fsm.State().ConfigEntries(nil, acl.WildcardEnterpriseMeta())
			require.NoError(t, err)
			for _, entry := range entries {
				controlled, ok := entry.(structs.ControlledConfigEntry)
				if !ok {
					continue
				}

				found := false
				for _, expected := range tc.finalEntries {
					if controlled.GetKind() == expected.GetKind() &&
						controlled.GetName() == expected.GetName() &&
						controlled.GetEnterpriseMeta().IsSame(expected.GetEnterpriseMeta()) {
						expectedStatus := expected.(structs.ControlledConfigEntry).GetStatus()
						acualStatus := controlled.GetStatus()
						statusEqual := acualStatus.SameConditions(expectedStatus)
						ppActual, err := json.MarshalIndent(acualStatus, "", "  ")
						require.NoError(t, err)
						ppExpected, err := json.MarshalIndent(expectedStatus, "", "  ")
						require.NoError(t, err)
						require.True(t, statusEqual, fmt.Sprintf("statuses are unequal (actual != expected): %+v != %+v", string(ppActual), string(ppExpected)))
						if bound, ok := controlled.(*structs.BoundAPIGatewayConfigEntry); ok {
							ppActual, err := json.MarshalIndent(bound, "", "  ")
							require.NoError(t, err)
							ppExpected, err := json.MarshalIndent(expected, "", "  ")
							require.NoError(t, err)
							require.True(t, bound.IsSame(expected.(*structs.BoundAPIGatewayConfigEntry)), fmt.Sprintf("api bound states do not match: %+v != %+v", string(ppActual), string(ppExpected)))
						}
						found = true
						break
					}
				}
				require.True(t, found, fmt.Sprintf("unexpected entry found: %+v", entry))
			}
			for _, expected := range tc.finalEntries {
				found := false
				for _, entry := range entries {
					if entry.GetKind() == expected.GetKind() &&
						entry.GetName() == expected.GetName() &&
						entry.GetEnterpriseMeta().IsSame(expected.GetEnterpriseMeta()) {
						found = true
						break
					}
				}
				require.True(t, found, fmt.Sprintf("expected entry not found: %+v", expected))
			}
			for _, queued := range tc.enqueued {
				found := false
				for _, entry := range controller.enqueued {
					if entry.Kind == queued.Kind &&
						entry.Name == queued.Name &&
						entry.Meta.IsSame(queued.Meta) {
						found = true
						break
					}
				}
				require.True(t, found, fmt.Sprintf("expected queued entry not found: %+v", queued))
			}
		})
	}
}
