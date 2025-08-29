//go:build consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package discoverychain

import (
	"testing"

	"github.com/hashicorp/consul/acl"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
)

func TestGatewayChainSynthesizer_Synthesize_Ent(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		synthesizer             *GatewayChainSynthesizer
		tcpRoutes               []*structs.TCPRouteConfigEntry
		httpRoutes              []*structs.HTTPRouteConfigEntry
		chains                  []*structs.CompiledDiscoveryChain
		expectedIngressServices []structs.IngressService
		expectedDiscoveryChains []*structs.CompiledDiscoveryChain
	}{
		"HTTPRoute-based listener with namespace": {
			synthesizer: NewGatewayChainSynthesizer("dc1", "domain", "suffix", &structs.APIGatewayConfigEntry{
				Kind: structs.APIGateway,
				Name: "gateway",
			}),
			httpRoutes: []*structs.HTTPRouteConfigEntry{
				{
					Kind:      structs.HTTPRoute,
					Name:      "http-route-0",
					Hostnames: []string{"foo.dev"},
					Rules: []structs.HTTPRouteRule{{
						Services: []structs.HTTPService{{
							Name: "foo",
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: "dev",
							},
						}},
					}},
				},
				{
					Kind:      structs.HTTPRoute,
					Name:      "http-route-1",
					Hostnames: []string{"foo.prod"},
					Rules: []structs.HTTPRouteRule{{
						Services: []structs.HTTPService{{
							Name: "foo",
							EnterpriseMeta: acl.EnterpriseMeta{
								Namespace: "prod",
							},
						}},
					}},
				},
			},
			chains: []*structs.CompiledDiscoveryChain{
				{
					ServiceName: "foo",
					Partition:   "default",
					Namespace:   "dev",
					Datacenter:  "dc1",
					Protocol:    "http",
					StartNode:   "resolver:foo.dev.default.dc1",
					Nodes: map[string]*structs.DiscoveryGraphNode{
						"resolver:foo.dev.default.dc1": {
							Type: "resolver",
							Name: "foo.dev.default.dc1",
							Resolver: &structs.DiscoveryResolver{
								Target:         "foo.dev.default.dc1",
								Default:        true,
								ConnectTimeout: 5000000000,
							},
						},
					},
					Targets: map[string]*structs.DiscoveryTarget{
						"foo.dev.default.dc1": {
							ID:             "foo.dev.default.dc1",
							Service:        "foo",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "dev",
							ConnectTimeout: 5000000000,
							SNI:            "foo.dev.dc1.internal.domain",
							Name:           "foo.dev.dc1.internal.domain",
						},
					},
				},
				{
					ServiceName: "foo",
					Partition:   "default",
					Namespace:   "prod",
					Datacenter:  "dc1",
					Protocol:    "http",
					StartNode:   "resolver:foo.prod.default.dc1",
					Nodes: map[string]*structs.DiscoveryGraphNode{
						"resolver:foo.prod.default.dc1": {
							Type: "resolver",
							Name: "foo.prod.default.dc1",
							Resolver: &structs.DiscoveryResolver{
								Target:         "foo.prod.default.dc1",
								Default:        true,
								ConnectTimeout: 5000000000,
							},
						},
					},
					Targets: map[string]*structs.DiscoveryTarget{
						"foo.prod.default.dc1": {
							ID:             "foo.prod.default.dc1",
							Service:        "foo",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "prod",
							ConnectTimeout: 5000000000,
							SNI:            "foo.prod.dc1.internal.domain",
							Name:           "foo.prod.dc1.internal.domain",
						},
					},
				},
			},
			expectedIngressServices: []structs.IngressService{
				{
					Name: "gateway-suffix-39150ba8",
					Hosts: []string{
						"foo.dev",
					},
				},
				{
					Name: "gateway-suffix-1dfba838",
					Hosts: []string{
						"foo.prod",
					},
				},
			},
			expectedDiscoveryChains: []*structs.CompiledDiscoveryChain{
				{
					ServiceName: "gateway-suffix-39150ba8",
					Partition:   "default",
					Namespace:   "default",
					Datacenter:  "dc1",
					Protocol:    "http",
					StartNode:   "router:gateway-suffix-39150ba8.default.default",
					Nodes: map[string]*structs.DiscoveryGraphNode{
						"router:gateway-suffix-39150ba8.default.default": {
							Type: "router",
							Name: "gateway-suffix-39150ba8.default.default",
							Routes: []*structs.DiscoveryRoute{{
								Definition: &structs.ServiceRoute{
									Match: &structs.ServiceRouteMatch{
										HTTP: &structs.ServiceRouteHTTPMatch{
											PathPrefix: "/",
										},
									},
									Destination: &structs.ServiceRouteDestination{
										Service:   "foo",
										Partition: "default",
										Namespace: "dev",
										RequestHeaders: &structs.HTTPHeaderModifiers{
											Add: make(map[string]string),
											Set: make(map[string]string),
										},
										ResponseHeaders: &structs.HTTPHeaderModifiers{
											Add: make(map[string]string),
											Set: make(map[string]string),
										},
									},
								},
								NextNode: "resolver:foo.dev.default.dc1",
							}},
						},
						"resolver:foo.dev.default.dc1": {
							Type: "resolver",
							Name: "foo.dev.default.dc1",
							Resolver: &structs.DiscoveryResolver{
								Target:         "foo.dev.default.dc1",
								Default:        true,
								ConnectTimeout: 5000000000,
							},
						},
						"resolver:foo.prod.default.dc1": {
							Type: "resolver",
							Name: "foo.prod.default.dc1",
							Resolver: &structs.DiscoveryResolver{
								Target:         "foo.prod.default.dc1",
								Default:        true,
								ConnectTimeout: 5000000000,
							},
						},
					},
					Targets: map[string]*structs.DiscoveryTarget{
						"gateway-suffix-39150ba8.default.default.dc1": {
							ID:             "gateway-suffix-39150ba8.default.default.dc1",
							Service:        "gateway-suffix-39150ba8",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "default",
							ConnectTimeout: 5000000000,
							SNI:            "gateway-suffix-39150ba8.default.dc1.internal.domain",
							Name:           "gateway-suffix-39150ba8.default.dc1.internal.domain",
						},
						"foo.dev.default.dc1": {
							ID:             "foo.dev.default.dc1",
							Service:        "foo",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "dev",
							ConnectTimeout: 5000000000,
							SNI:            "foo.dev.dc1.internal.domain",
							Name:           "foo.dev.dc1.internal.domain",
						},
						"foo.prod.default.dc1": {
							ID:             "foo.prod.default.dc1",
							Service:        "foo",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "prod",
							ConnectTimeout: 5000000000,
							SNI:            "foo.prod.dc1.internal.domain",
							Name:           "foo.prod.dc1.internal.domain",
						},
					},
				},
				{
					ServiceName: "gateway-suffix-1dfba838",
					Partition:   "default",
					Namespace:   "default",
					Datacenter:  "dc1",
					Protocol:    "http",
					StartNode:   "router:gateway-suffix-1dfba838.default.default",
					Nodes: map[string]*structs.DiscoveryGraphNode{
						"router:gateway-suffix-1dfba838.default.default": {
							Type: "router",
							Name: "gateway-suffix-1dfba838.default.default",
							Routes: []*structs.DiscoveryRoute{{
								Definition: &structs.ServiceRoute{
									Match: &structs.ServiceRouteMatch{
										HTTP: &structs.ServiceRouteHTTPMatch{
											PathPrefix: "/",
										},
									},
									Destination: &structs.ServiceRouteDestination{
										Service:   "foo",
										Partition: "default",
										Namespace: "prod",
										RequestHeaders: &structs.HTTPHeaderModifiers{
											Add: make(map[string]string),
											Set: make(map[string]string),
										},
										ResponseHeaders: &structs.HTTPHeaderModifiers{
											Add: make(map[string]string),
											Set: make(map[string]string),
										},
									},
								},
								NextNode: "resolver:foo.prod.default.dc1",
							}},
						},
						"resolver:foo.dev.default.dc1": {
							Type: "resolver",
							Name: "foo.dev.default.dc1",
							Resolver: &structs.DiscoveryResolver{
								Target:         "foo.dev.default.dc1",
								Default:        true,
								ConnectTimeout: 5000000000,
							},
						},
						"resolver:foo.prod.default.dc1": {
							Type: "resolver",
							Name: "foo.prod.default.dc1",
							Resolver: &structs.DiscoveryResolver{
								Target:         "foo.prod.default.dc1",
								Default:        true,
								ConnectTimeout: 5000000000,
							},
						},
					},
					Targets: map[string]*structs.DiscoveryTarget{
						"gateway-suffix-1dfba838.default.default.dc1": {
							ID:             "gateway-suffix-1dfba838.default.default.dc1",
							Service:        "gateway-suffix-1dfba838",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "default",
							ConnectTimeout: 5000000000,
							SNI:            "gateway-suffix-1dfba838.default.dc1.internal.domain",
							Name:           "gateway-suffix-1dfba838.default.dc1.internal.domain",
						},
						"foo.dev.default.dc1": {
							ID:             "foo.dev.default.dc1",
							Service:        "foo",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "dev",
							ConnectTimeout: 5000000000,
							SNI:            "foo.dev.dc1.internal.domain",
							Name:           "foo.dev.dc1.internal.domain",
						},
						"foo.prod.default.dc1": {
							ID:             "foo.prod.default.dc1",
							Service:        "foo",
							Datacenter:     "dc1",
							Partition:      "default",
							Namespace:      "prod",
							ConnectTimeout: 5000000000,
							SNI:            "foo.prod.dc1.internal.domain",
							Name:           "foo.prod.dc1.internal.domain",
						},
					},
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tc.synthesizer.SetHostname("*")

			for _, tcpRoute := range tc.tcpRoutes {
				tc.synthesizer.AddTCPRoute(*tcpRoute)
			}
			for _, httpRoute := range tc.httpRoutes {
				tc.synthesizer.AddHTTPRoute(*httpRoute)
			}

			ingressServices, discoveryChains, err := tc.synthesizer.Synthesize(tc.chains...)

			require.NoError(t, err)
			require.ElementsMatch(t, tc.expectedIngressServices, ingressServices)
			require.ElementsMatch(t, tc.expectedDiscoveryChains, discoveryChains)
		})
	}
}
