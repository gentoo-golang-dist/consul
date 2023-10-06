//go:build consulent

package localratelimiter

import (
	"fmt"
	"testing"
	"time"

	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	envoy_listener_v3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_ratelimit "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/local_ratelimit/v3"
	envoy_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	envoy_type_v3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/envoyextensions/extensioncommon"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/consul/proto/private/prototest"
)

func TestConstructor(t *testing.T) {
	cases := map[string]struct {
		args      func(*extensioncommon.RuntimeConfig)
		expect    ratelimit
		expectErr string
	}{
		"invalid name": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = "bad"
			},
			expectErr: fmt.Sprintf("expected extension name %q but got %q", Name, "bad"),
		},
		"RequestsPerSecond is negative": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsPerSecond": -1,
					},
				}
			},
			expectErr: "RequestsPerSecond must be positive, got -1",
		},
		"RequestsMaxBurst is negative": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsMaxBurst": -1,
					},
				}
			},
			expectErr: "RequestsMaxBurst must be positive, got -1",
		},
		"RequestsMaxBurst without RequestsPerSecond": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsMaxBurst": 1000,
					},
				}
			},
			expectErr: "RequestsPerSecond must be greater than 0 if RequestsMaxBurst is set",
		},
		"Unset RequestsMaxBurst inherits from RequestsPerSecond": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsPerSecond": 1000,
					},
				}
			},
			expect: ratelimit{
				Local: LocalConfig{
					RequestsPerSecond: 1000,
					RequestsMaxBurst:  1000,
				},
			},
		},
		"RequestsPercentEnabled is negative": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsPercentEnabled": -1,
					},
				}
			},
			expectErr: "RequestsPercentEnabled must be between 0 and 100, got -1",
		},
		"RequestsPercentEnforced is negative": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsPercentEnforced": -1,
					},
				}
			},
			expectErr: "RequestsPercentEnforced must be between 0 and 100, got -1",
		},
		"RequestsPercentEnabled is >100": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsPercentEnabled": 101,
					},
				}
			},
			expectErr: "RequestsPercentEnabled must be between 0 and 100, got 101",
		},
		"RequestsPercentEnforced is >100": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsPercentEnforced": 101,
					},
				}
			},
			expectErr: "RequestsPercentEnforced must be between 0 and 100, got 101",
		},
		"Route defines two Path*": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact":  "exact",
								"PathPrefix": "prefix",
							},
						},
					},
				}
			},
			expectErr: "Routes[0] must define exactly one of PathExact, PathPrefix, or PathRegex",
		},
		"Route does not define RequestsPerSecond": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact": "exact",
							},
						},
					},
				}
			},
			expectErr: "Routes[0].RequestsPerSecond must be greater than 0, got 0",
		},
		"Route has negative RequestsMaxBurst": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact":        "exact",
								"RequestsMaxBurst": -1,
							},
						},
					},
				}
			},
			expectErr: "Routes[0].RequestsMaxBurst must be positive, got 0",
		},
		"Route has negative RequestsPercentEnabled": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact":              "exact",
								"RequestsPerSecond":      100,
								"RequestsPercentEnabled": -1,
							},
						},
					},
				}
			},
			expectErr: "Routes[0].RequestsPercentEnabled must be between 0 and 100, got -1",
		},
		"Route has negative RequestsPercentEnforced": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact":               "exact",
								"RequestsPerSecond":       100,
								"RequestsPercentEnforced": -1,
							},
						},
					},
				}
			},
			expectErr: "Routes[0].RequestsPercentEnforced must be between 0 and 100, got -1",
		},
		"Route has >100 RequestsPercentEnabled": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact":              "exact",
								"RequestsPerSecond":      100,
								"RequestsPercentEnabled": 101,
							},
						},
					},
				}
			},
			expectErr: "Routes[0].RequestsPercentEnabled must be between 0 and 100, got 101",
		},
		"Route has >100 RequestsPercentEnforced": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact":               "exact",
								"RequestsPerSecond":       100,
								"RequestsPercentEnforced": 101,
							},
						},
					},
				}
			},
			expectErr: "Routes[0].RequestsPercentEnforced must be between 0 and 100, got 101",
		},
		"Route has MaxBurstRequest but no RequestsPersecond": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact": "exact",
							},
						},
					},
				}
			},
			expectErr: "Routes[0].RequestsPerSecond must be greater than 0, got 0",
		},
		"unset Route RequestsMaxBurst inherits from RequestsPerSecond": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"Routes": []map[string]any{
							{
								"PathExact":         "exact",
								"RequestsPerSecond": 2000,
							},
						},
					},
				}
			},
			expect: ratelimit{
				Local: LocalConfig{
					Routes: []LocalRouteConfig{
						{
							PathExact:         "exact",
							RequestsPerSecond: 2000,
							RequestsMaxBurst:  2000,
						},
					},
				},
			},
		},
		"must define RequestsPerSecond": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{},
				}
			},
			expectErr: "At least one of top-level or route-level RequestsPerSecond must be set.",
		},
		"bit of everything": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Arguments = map[string]any{
					"Local": map[string]any{
						"RequestsPerSecond": 1000,
						"RequestsMaxBurst":  2000,
						"Routes": []map[string]any{
							{
								"PathExact":         "exact",
								"RequestsPerSecond": 2000,
							},
							{
								"PathRegex":         "/.*",
								"RequestsPerSecond": 1234,
								"RequestsMaxBurst":  2345,
							},
						},
					},
				}
			},
			expect: ratelimit{
				Local: LocalConfig{
					RequestsPerSecond: 1000,
					RequestsMaxBurst:  2000,
					Routes: []LocalRouteConfig{
						{
							PathExact:         "exact",
							RequestsPerSecond: 2000,
							RequestsMaxBurst:  2000,
						},
						{
							PathRegex:         "/.*",
							RequestsPerSecond: 1234,
							RequestsMaxBurst:  2345,
						},
					},
				},
			},
		},
	}

	for n, tc := range cases {
		t.Run(n, func(t *testing.T) {
			ext := &extensioncommon.RuntimeConfig{
				Protocol: "http",
				EnvoyExtension: api.EnvoyExtension{
					Name:      Name,
					Arguments: map[string]any{},
				},
			}
			tc.args(ext)

			rl, err := Constructor(ext.EnvoyExtension)
			if tc.expectErr == "" {
				require.NoError(t, err)
				require.Equal(t, &extensioncommon.BasicEnvoyExtender{Extension: &tc.expect}, rl)
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectErr)
			}
		})
	}
}

func Test_ratelimit_PatchFilters(t *testing.T) {
	// since PatchFilters mutates the slice ensure we clone ff
	// before passing to tests
	ff := []*envoy_listener_v3.Filter{
		{
			Name: "envoy.filters.network.http_connection_manager",
			ConfigType: &envoy_listener_v3.Filter_TypedConfig{
				TypedConfig: makeAny(&envoy_http_v3.HttpConnectionManager{
					HttpFilters: makeTestHttpFilters(),
					RouteSpecifier: &envoy_http_v3.HttpConnectionManager_RouteConfig{
						RouteConfig: &envoy_route_v3.RouteConfiguration{
							VirtualHosts: []*envoy_route_v3.VirtualHost{
								{
									Name:    xdscommon.PublicListenerName,
									Domains: []string{"*"},
									Routes:  makeTestRoutes(),
								},
							},
						},
					},
				}),
			},
		},
	}

	rl := &ratelimit{
		Local: LocalConfig{
			RequestsPerSecond:       1234,
			RequestsMaxBurst:        2345,
			RequestsPercentEnabled:  100,
			RequestsPercentEnforced: 100,
			Routes: []LocalRouteConfig{
				{
					PathExact:               "/admin",
					RequestsPerSecond:       111,
					RequestsMaxBurst:        222,
					RequestsPercentEnabled:  100,
					RequestsPercentEnforced: 100,
				},
				{
					PathPrefix:              "/api",
					RequestsPerSecond:       333,
					RequestsPercentEnabled:  50,
					RequestsPercentEnforced: 50,
				},
			},
		},
	}
	require.NoError(t, rl.validate())

	t.Run("no-op if not inbound", func(t *testing.T) {
		got, err := rl.PatchFilters(
			&extensioncommon.RuntimeConfig{
				Protocol: "http",
			},
			deepCopyProto(ff),
			false,
		)
		require.NoError(t, err)
		prototest.AssertDeepEqual(t, ff, got)
	})

	t.Run("error if invalid protocol", func(t *testing.T) {
		got, err := rl.PatchFilters(
			&extensioncommon.RuntimeConfig{
				Protocol: "tcp",
			},
			deepCopyProto(ff),
			true,
		)
		require.ErrorContains(t, err, "unsupported protocol")
		prototest.AssertDeepEqual(t, ff, got)
	})

	t.Run("successful patch", func(t *testing.T) {
		got, err := rl.PatchFilters(
			&extensioncommon.RuntimeConfig{
				Protocol: "http",
			},
			deepCopyProto(ff),
			true,
		)
		require.NoError(t, err)

		hcm, _, err := extensioncommon.GetHTTPConnectionManager(got...)
		require.NoError(t, err)

		t.Run("top-level filter inserted", func(t *testing.T) {
			expect := &envoy_http_v3.HttpFilter{
				Name: "envoy.filters.http.local_ratelimit",
				ConfigType: &envoy_http_v3.HttpFilter_TypedConfig{
					TypedConfig: makeAny(&envoy_ratelimit.LocalRateLimit{
						StatPrefix: xdscommon.PublicListenerName,
						TokenBucket: &envoy_type_v3.TokenBucket{
							FillInterval:  durationpb.New(time.Second),
							TokensPerFill: wrapperspb.UInt32(1234),
							MaxTokens:     uint32(2345),
						},
						FilterEnabled: &envoy_core_v3.RuntimeFractionalPercent{
							DefaultValue: &envoy_type_v3.FractionalPercent{
								Numerator:   100,
								Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
							},
						},
						FilterEnforced: &envoy_core_v3.RuntimeFractionalPercent{
							DefaultValue: &envoy_type_v3.FractionalPercent{
								Numerator:   100,
								Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
							},
						},
					}),
				},
			}

			// Expect the ratelimit filter at index 1 (after rbac)
			expectFilters := makeTestHttpFilters()[:1]
			expectFilters = append(expectFilters, expect)
			expectFilters = append(expectFilters, makeTestHttpFilters()[1:]...)

			prototest.AssertDeepEqual(t, hcm.GetHttpFilters(), expectFilters)
		})

		publicListener := getPublicListener(hcm)
		require.Len(t, publicListener.GetRoutes(), 3,
			"public listener does not have expected number of routes")

		t.Run("inserted route for /admin", func(t *testing.T) {
			expect := &envoy_route_v3.Route{
				Match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Path{
						Path: "/admin",
					},
				},
				Action: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
							Cluster: xdscommon.LocalAppClusterName,
						},
					},
				},
				TypedPerFilterConfig: map[string]*anypb.Any{
					"envoy.filters.http.local_ratelimit": makeAny(
						&envoy_ratelimit.LocalRateLimit{
							StatPrefix: xdscommon.PublicListenerName,
							TokenBucket: &envoy_type_v3.TokenBucket{
								FillInterval:  durationpb.New(time.Second),
								TokensPerFill: wrapperspb.UInt32(111),
								MaxTokens:     uint32(222),
							},
							FilterEnabled: &envoy_core_v3.RuntimeFractionalPercent{
								DefaultValue: &envoy_type_v3.FractionalPercent{
									Numerator:   100,
									Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
								},
							},
							FilterEnforced: &envoy_core_v3.RuntimeFractionalPercent{
								DefaultValue: &envoy_type_v3.FractionalPercent{
									Numerator:   100,
									Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
								},
							},
						},
					),
				},
			}

			prototest.AssertContainsElement(t, publicListener.GetRoutes(), expect)
		})
		t.Run("updated route for /api", func(t *testing.T) {
			expect := &envoy_route_v3.Route{
				Match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/api",
					},
				},
				Action: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
							Cluster: xdscommon.LocalAppClusterName,
						},
						Timeout: durationpb.New(3 * time.Second), // should be preserved
					},
				},
				TypedPerFilterConfig: map[string]*anypb.Any{
					"envoy.filters.http.local_ratelimit": makeAny(
						&envoy_ratelimit.LocalRateLimit{
							StatPrefix: xdscommon.PublicListenerName,
							TokenBucket: &envoy_type_v3.TokenBucket{
								FillInterval:  durationpb.New(time.Second),
								TokensPerFill: wrapperspb.UInt32(333),
								MaxTokens:     uint32(333),
							},
							FilterEnabled: &envoy_core_v3.RuntimeFractionalPercent{
								DefaultValue: &envoy_type_v3.FractionalPercent{
									Numerator:   50,
									Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
								},
							},
							FilterEnforced: &envoy_core_v3.RuntimeFractionalPercent{
								DefaultValue: &envoy_type_v3.FractionalPercent{
									Numerator:   50,
									Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
								},
							},
						},
					),
				},
			}

			prototest.AssertContainsElement(t, publicListener.GetRoutes(), expect)
		})

		t.Run("route ordering is correct", func(t *testing.T) {
			expect := []*envoy_route_v3.RouteMatch{
				{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/api",
					},
				},
				{
					PathSpecifier: &envoy_route_v3.RouteMatch_Path{
						Path: "/admin",
					},
				},
				{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/",
					},
				},
			}
			for i, match := range expect {
				prototest.AssertDeepEqual(t, match, publicListener.GetRoutes()[i].Match)
			}
		})
	})

}

func makeTestRoutes() []*envoy_route_v3.Route {
	return []*envoy_route_v3.Route{
		{
			Match: &envoy_route_v3.RouteMatch{
				PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
					Prefix: "/api",
				},
			},
			Action: &envoy_route_v3.Route_Route{
				Route: &envoy_route_v3.RouteAction{
					ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
						Cluster: xdscommon.LocalAppClusterName,
					},
					Timeout: durationpb.New(time.Second * 3),
				},
			},
		},
		{
			Match: &envoy_route_v3.RouteMatch{
				PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
					Prefix: "/",
				},
			},
			Action: &envoy_route_v3.Route_Route{
				Route: &envoy_route_v3.RouteAction{
					ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
						Cluster: xdscommon.LocalAppClusterName,
					},
				},
			},
		},
	}
}

func deepCopyProto[T proto.Message](src []T) []T {
	dst := make([]T, len(src))
	for i, v := range src {
		dst[i] = v
	}
	return dst
}

func makeAny(m proto.Message) *anypb.Any {
	v, err := anypb.New(m)
	if err != nil {
		panic(err)
	}
	return v
}

func makeTestHttpFilters() []*envoy_http_v3.HttpFilter {
	return []*envoy_http_v3.HttpFilter{
		{Name: "envoy.filters.http.rbac"},
		{Name: "foo"},
		{Name: "envoy.filters.http.router"},
		{Name: "bar"},
	}
}
