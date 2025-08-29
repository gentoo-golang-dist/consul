package faultinjection

import (
	"fmt"
	"testing"
	"time"

	envoy_listener_v3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_fault_common_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/common/fault/v3"
	envoy_fault_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/fault/v3"
	envoy_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	envoy_type_v3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/envoyextensions/extensioncommon"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/consul/proto/private/prototest"
)

func TestFilter_Constructor(t *testing.T) {
	cases := map[string]struct {
		args      func(config *extensioncommon.RuntimeConfig)
		expect    filter
		expectErr string
	}{
		"invalid name": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = "foobar"
			},
			expectErr: fmt.Sprintf("expected extension name %q but got %q", Name, "foobar"),
		},
		"no percentages set": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Abort": map[string]any{
							"Percentage": 0,
						},
						"Delay": map[string]any{
							"Percentage": 0,
						},
						"Bandwidth": map[string]any{
							"Percentage": 0,
						},
					},
				}
			},
			expectErr: "at least one of AbortPercentage, DelayPercentage, or BandwidthPercentage must be greater than 0",
		},
		"abort percentage over 100": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Abort": map[string]any{
							"Percentage": 101,
						},
					},
				}
			},
			expectErr: "AbortPercentage must be in the range of 0 to 100, inclusive",
		},
		"delay percentage over 100": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Delay": map[string]any{
							"Percentage": 101,
						},
					},
				}
			},
			expectErr: "DelayPercentage must be in the range of 0 to 100, inclusive",
		},
		"bandwidth percentage over 100": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Bandwidth": map[string]any{
							"Percentage": 101,
						},
					},
				}
			},
			expectErr: "BandwidthPercentage must be in the range of 0 to 100, inclusive",
		},
		"no abort status set": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Abort": map[string]any{
							"Percentage": 10,
						},
					},
				}
			},
			expectErr: "when AbortPercentage is greater than 0, exactly one of AbortHTTPStatus and AbortGRPCStatus must be set to a value greater than 0",
		},
		"no fixed delay set": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Delay": map[string]any{
							"Percentage": 10,
						},
					},
				}
			},
			expectErr: "when DelayPercentage is greater than 0, DelayDuration must be set to a value greater than 0",
		},
		"no bandwidth limit set": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Bandwidth": map[string]any{
							"Percentage": 10,
						},
					},
				}
			},
			expectErr: "when BandwidthPercentage is greater than 0, BandwidthLimit must be set to a value greater than 0",
		},
		"all filters set": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Abort": map[string]any{
							"Percentage": 10,
							"HTTPStatus": 403,
						},

						"Delay": map[string]any{
							"Percentage": 10,
							"Duration":   500,
						},
						"Bandwidth": map[string]any{
							"Percentage": 10,
							"Limit":      100,
						},
					},
				}
			},
			expect: filter{
				Config: Config{
					Abort: Abort{
						Percentage: 10,
						HTTPStatus: 403,
					},
					Delay: Delay{
						Percentage: 10,
						Duration:   500,
					},
					Bandwidth: Bandwidth{
						Percentage: 10,
						Limit:      100,
					},
				},
			},
		},
		"all filters set with header": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Headers": []map[string]any{
							{
								"Name":  "foo",
								"Exact": "bar",
							},
						},
						"Abort": map[string]any{
							"Percentage": 10,
							"HTTPStatus": 403,
						},
						"Delay": map[string]any{
							"Percentage": 10,
							"Duration":   500,
						},
						"Bandwidth": map[string]any{
							"Percentage": 10,
							"Limit":      100,
						},
					},
				}
			},
			expect: filter{
				Config: Config{
					Headers: Headers{
						{
							Name:  "foo",
							Exact: "bar",
						},
					},
					Abort: Abort{
						Percentage: 10,
						HTTPStatus: 403,
					},
					Delay: Delay{
						Percentage: 10,
						Duration:   500,
					},
					Bandwidth: Bandwidth{
						Percentage: 10,
						Limit:      100,
					},
				},
			},
		},
		"all filters set with invalid header": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Headers": []map[string]any{
							{
								"Name": "foo",
							},
						},
						"Abort": map[string]any{
							"Percentage": 10,
							"HTTPStatus": 403,
						},
						"Delay": map[string]any{
							"Percentage": 10,
							"Duration":   500,
						},
						"Bandwidth": map[string]any{
							"Percentage": 10,
							"Limit":      100,
						},
					},
				}
			},
			expectErr: "header foo must have exactly one matching specifier: exactly one of Present, Exact, Prefix, Suffix, or Regex must be set",
		},
		"all filters set with no name header": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Headers": []map[string]any{
							{
								"Exact": "foo",
							},
						},
						"Abort": map[string]any{
							"Percentage": 10,
							"HTTPStatus": 403,
						},
						"Delay": map[string]any{
							"Percentage": 10,
							"Duration":   500,
						},
						"Bandwidth": map[string]any{
							"Percentage": 10,
							"Limit":      100,
						},
					},
				}
			},
			expectErr: "header Name may not be empty",
		},
		"all filters set with invalid header with multiple matchers": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Headers": []map[string]any{
							{
								"Name":    "foo",
								"Present": true,
								"Exact":   "bar",
							},
						},
						"Abort": map[string]any{
							"Percentage": 10,
							"HTTPStatus": 403,
						},
						"Delay": map[string]any{
							"Percentage": 10,
							"Duration":   500,
						},
						"Bandwidth": map[string]any{
							"Percentage": 10,
							"Limit":      100,
						},
					},
				}
			},
			expectErr: "header foo must have exactly one matching specifier: exactly one of Present, Exact, Prefix, Suffix, or Regex must be set",
		},
		"abort filter set with http status": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Abort": map[string]any{
							"Percentage": 10,
							"HTTPStatus": 403,
						},
					},
				}
			},
			expect: filter{
				Config: Config{
					Abort: Abort{
						Percentage: 10,
						HTTPStatus: 403,
					},
				},
			},
		},
		"abort filter set with grpc status": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Abort": map[string]any{
							"Percentage": 10,
							"GRPCStatus": 2,
						},
					},
				}
			},
			expect: filter{
				Config: Config{
					Abort: Abort{
						Percentage: 10,
						GRPCStatus: 2,
					},
				},
			},
		},
		"delay filter set": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Delay": map[string]any{
							"Percentage": 10,
							"Duration":   500,
						},
					},
				}
			},
			expect: filter{
				Config: Config{
					Delay: Delay{
						Percentage: 10,
						Duration:   500,
					},
				},
			},
		},
		"bandwidth filter set": {
			args: func(config *extensioncommon.RuntimeConfig) {
				config.EnvoyExtension.Name = Name
				config.EnvoyExtension.Arguments = map[string]any{
					"Config": map[string]any{
						"Bandwidth": map[string]any{
							"Percentage": 10,
							"Limit":      100,
						},
					},
				}
			},
			expect: filter{
				Config: Config{
					Bandwidth: Bandwidth{
						Percentage: 10,
						Limit:      100,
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

			fi, err := Constructor(ext.EnvoyExtension)
			if tc.expectErr == "" {
				require.NoError(t, err)
				require.Equal(t, &extensioncommon.BasicEnvoyExtender{Extension: &tc.expect}, fi)
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectErr)
			}
		})
	}
}

func TestFilter_PatchFilters(t *testing.T) {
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
								},
							},
						},
					},
				}),
			},
		},
	}

	fi := &filter{
		Config: Config{
			Abort: Abort{
				Percentage: 10,
				HTTPStatus: 500,
			},
			Delay: Delay{
				Percentage: 10,
				Duration:   500,
			},
			Bandwidth: Bandwidth{
				Percentage: 10,
				Limit:      100,
			},
		},
	}
	require.NoError(t, fi.Config.validate())

	t.Run("no-op if not inbound", func(t *testing.T) {
		got, err := fi.PatchFilters(
			&extensioncommon.RuntimeConfig{
				Protocol: "http",
			},
			deepCopyProto(ff),
			false)
		require.NoError(t, err)
		prototest.AssertDeepEqual(t, ff, got)
	})

	t.Run("successful patch", func(t *testing.T) {
		got, err := fi.PatchFilters(
			&extensioncommon.RuntimeConfig{
				Protocol: "http",
			},
			deepCopyProto(ff),
			true)
		require.NoError(t, err)

		hcm, _, err := extensioncommon.GetHTTPConnectionManager(got...)
		require.NoError(t, err)

		expect := &envoy_http_v3.HttpFilter{
			Name: EnvoyName,
			ConfigType: &envoy_http_v3.HttpFilter_TypedConfig{
				TypedConfig: makeAny(&envoy_fault_http_v3.HTTPFault{
					Delay: &envoy_fault_common_v3.FaultDelay{
						FaultDelaySecifier: &envoy_fault_common_v3.FaultDelay_FixedDelay{
							FixedDelay: durationpb.New(time.Duration(500) * time.Millisecond),
						},
						Percentage: &envoy_type_v3.FractionalPercent{
							Numerator:   uint32(10),
							Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
						},
					},
					Abort: &envoy_fault_http_v3.FaultAbort{
						ErrorType: &envoy_fault_http_v3.FaultAbort_HttpStatus{
							HttpStatus: 500,
						},
						Percentage: &envoy_type_v3.FractionalPercent{
							Numerator:   uint32(10),
							Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
						},
					},
					UpstreamCluster: "local_app",
					ResponseRateLimit: &envoy_fault_common_v3.FaultRateLimit{
						LimitType: &envoy_fault_common_v3.FaultRateLimit_FixedLimit_{
							FixedLimit: &envoy_fault_common_v3.FaultRateLimit_FixedLimit{
								LimitKbps: uint64(100),
							},
						},
						Percentage: &envoy_type_v3.FractionalPercent{
							Numerator:   uint32(10),
							Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
						},
					},
				}),
			},
		}

		// Expect the fault injection filter at index 0
		expectFilters := []*envoy_http_v3.HttpFilter{expect}
		expectFilters = append(expectFilters, makeTestHttpFilters()...)

		prototest.AssertDeepEqual(t, hcm.GetHttpFilters(), expectFilters)
	})
}

// TODO: These are duplicates of the ones in the local rate limiting tests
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
