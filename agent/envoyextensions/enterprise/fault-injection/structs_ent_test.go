package faultinjection

import (
	"testing"

	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_matcher_v3 "github.com/envoyproxy/go-control-plane/envoy/type/matcher/v3"
	"github.com/stretchr/testify/require"
)

func TestHeader_validate(t *testing.T) {
	cases := map[string]struct {
		args      Header
		expectErr string
	}{
		"empty name": {
			args: Header{
				Name:    "",
				Present: true,
			},
			expectErr: "header Name may not be empty",
		},
		"no matcher set": {
			args: Header{
				Name:    "foobar",
				Present: false,
				Exact:   "",
				Prefix:  "",
				Suffix:  "",
				Regex:   "",
				Invert:  false,
			},
			expectErr: "header foobar must have exactly one matching specifier: exactly one of Present, Exact, Prefix, Suffix, or Regex must be set",
		},
		"multiple matcher set": {
			args: Header{
				Name:    "foobar",
				Present: true,
				Exact:   "baz",
			},
			expectErr: "header foobar must have exactly one matching specifier: exactly one of Present, Exact, Prefix, Suffix, or Regex must be set",
		},
		"no issue expected": {
			args: Header{
				Name:    "foobar",
				Present: true,
			},
			expectErr: "",
		},
	}

	for n, tc := range cases {
		t.Run(n, func(t *testing.T) {
			err := tc.args.validate()
			if tc.expectErr == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectErr)
			}
		})
	}
}

func TestHeader_toEnvoy(t *testing.T) {
	cases := map[string]struct {
		args   Headers
		expect []*envoy_route_v3.HeaderMatcher
	}{
		"empty headers": {
			args:   []Header{},
			expect: nil,
		},
		"single present header": {
			args: []Header{
				{
					Name:    "foobar",
					Present: true,
				},
			},
			expect: []*envoy_route_v3.HeaderMatcher{
				{
					Name: "foobar",
					HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_PresentMatch{
						PresentMatch: true,
					},
					InvertMatch: false,
				},
			},
		},
		"single exact header": {
			args: []Header{
				{
					Name:  "foobar",
					Exact: "baz",
				},
			},
			expect: []*envoy_route_v3.HeaderMatcher{
				{
					Name: "foobar",
					HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_StringMatch{
						StringMatch: &envoy_matcher_v3.StringMatcher{
							MatchPattern: &envoy_matcher_v3.StringMatcher_Exact{
								Exact: "baz",
							},
							IgnoreCase: false,
						},
					},
					InvertMatch: false,
				},
			},
		},
		"single prefix header": {
			args: []Header{
				{
					Name:   "foobar",
					Prefix: "baz-",
				},
			},
			expect: []*envoy_route_v3.HeaderMatcher{
				{
					Name: "foobar",
					HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_StringMatch{
						StringMatch: &envoy_matcher_v3.StringMatcher{
							MatchPattern: &envoy_matcher_v3.StringMatcher_Prefix{
								Prefix: "baz-",
							},
							IgnoreCase: false,
						},
					},
					InvertMatch: false,
				},
			},
		},
		"single suffix header": {
			args: []Header{
				{
					Name:   "foobar",
					Suffix: "-baz",
				},
			},
			expect: []*envoy_route_v3.HeaderMatcher{
				{
					Name: "foobar",
					HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_StringMatch{
						StringMatch: &envoy_matcher_v3.StringMatcher{
							MatchPattern: &envoy_matcher_v3.StringMatcher_Suffix{
								Suffix: "-baz",
							},
							IgnoreCase: false,
						},
					},
					InvertMatch: false,
				},
			},
		},
		"single regex header": {
			args: []Header{
				{
					Name:  "foobar",
					Regex: "baz*",
				},
			},
			expect: []*envoy_route_v3.HeaderMatcher{
				{
					Name: "foobar",
					HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_StringMatch{
						StringMatch: &envoy_matcher_v3.StringMatcher{
							MatchPattern: &envoy_matcher_v3.StringMatcher_SafeRegex{
								SafeRegex: &envoy_matcher_v3.RegexMatcher{
									EngineType: &envoy_matcher_v3.RegexMatcher_GoogleRe2{
										// This is deprecated but there does not appear to be any other options supported (?)
										// Well, the code says deprecated but the docs do not.
										// https://www.envoyproxy.io/docs/envoy/latest/api-v3/type/matcher/v3/regex.proto#envoy-v3-api-msg-type-matcher-v3-regexmatcher
										GoogleRe2: &envoy_matcher_v3.RegexMatcher_GoogleRE2{},
									},
									Regex: "baz*",
								},
							},
							IgnoreCase: false,
						},
					},
					InvertMatch: false,
				},
			},
		},
	}

	for n, tc := range cases {
		t.Run(n, func(t *testing.T) {
			headers := tc.args.toEnvoy()
			require.Equal(t, tc.expect, headers)
		})
	}
}
