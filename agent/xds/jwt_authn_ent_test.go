//go:build consulent

package xds

import (
	"fmt"
	"path/filepath"
	"testing"

	corev3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	envoy_http_jwt_authn_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/jwt_authn/v3"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
)

func TestFlattenProviders(t *testing.T) {
	testCases := map[string]struct {
		providersBySection [][]*structs.APIGatewayJWTProvider
		expectedOutput     map[string][]*structs.APIGatewayJWTClaimVerification
	}{
		"override only": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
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
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "admin",
					},
				},
			},
		},
		"override and route - no overlap on claims": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"status"},
								Value: "active",
							},
						},
					},
				},
				{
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
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"status"},
						Value: "active",
					},
					{
						Path:  []string{"role"},
						Value: "admin",
					},
				},
			},
		},
		"override + route + default - no overlap on claims": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"status"},
								Value: "active",
							},
						},
					},
				},
				{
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
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"location"},
								Value: "internet",
							},
						},
					},
				},
			},
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"status"},
						Value: "active",
					},
					{
						Path:  []string{"role"},
						Value: "admin",
					},
					{
						Path:  []string{"location"},
						Value: "internet",
					},
				},
			},
		},
		"override + default - no overlap on claims": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"status"},
								Value: "active",
							},
						},
					},
				},
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"location"},
								Value: "internet",
							},
						},
					},
				},
			},
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"status"},
						Value: "active",
					},
					{
						Path:  []string{"location"},
						Value: "internet",
					},
				},
			},
		},
		"override and route - overlap on claims": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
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
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"role"},
								Value: "user",
							},
						},
					},
				},
			},
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "admin",
					},
				},
			},
		},
		"override + route + default - overlap": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"role"},
								Value: "user",
							},
						},
					},
				},
				{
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
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"role"},
								Value: "superadmin",
							},
						},
					},
				},
			},
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "user",
					},
				},
			},
		},
		"route only": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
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
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "admin",
					},
				},
			},
		},
		"route + default - no overlap": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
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
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"status"},
								Value: "active",
							},
						},
					},
				},
			},
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "admin",
					},
					{
						Path:  []string{"status"},
						Value: "active",
					},
				},
			},
		},
		"route + default - overlap": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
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
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"role"},
								Value: "superadmin",
							},
						},
					},
				},
			},
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "admin",
					},
				},
			},
		},
		"default only": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"role"},
								Value: "superadmin",
							},
						},
					},
				},
			},
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "superadmin",
					},
				},
			},
		},
		"multiple providers": {
			providersBySection: [][]*structs.APIGatewayJWTProvider{
				{
					{
						Name: "okta",
						VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
							{
								Path:  []string{"role"},
								Value: "superadmin",
							},
						},
					},
				},
				{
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
			expectedOutput: map[string][]*structs.APIGatewayJWTClaimVerification{
				"okta": {
					{
						Path:  []string{"role"},
						Value: "superadmin",
					},
				},
				"local": {
					{
						Path:  []string{"role"},
						Value: "admin",
					},
				},
			},
		},
	}

	for name, testCase := range testCases {
		testCase := testCase
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			actual := flattenProviders(testCase.providersBySection...)
			require.Equal(t, len(testCase.expectedOutput), len(actual))

			for _, provider := range actual {
				actualClaims := provider.VerifyClaims
				expectedClaims := testCase.expectedOutput[provider.Name]
				require.ElementsMatch(t, expectedClaims, actualClaims)
			}
		})
	}
}

func Test_keyForRoute(t *testing.T) {
	type args struct {
		listener structs.APIGatewayListener
		route    *structs.HTTPRouteConfigEntry
		match    structs.HTTPMatch
		service  structs.HTTPService
	}
	tests := map[string]struct {
		args args
		want string
	}{
		"match with all fields to match on": {
			args: args{
				listener: structs.APIGatewayListener{
					Name: "my-listener",
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route-name",
				},
				match: structs.HTTPMatch{
					Headers: []structs.HTTPHeaderMatch{
						{
							Match: "Prefix",
							Name:  "h1",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "h2",
							Value: "two",
						},
					},
					Method: "GET",
					Path: structs.HTTPPathMatch{
						Match: "Prefix",
						Value: "/admin",
					},
					Query: []structs.HTTPQueryMatch{
						{
							Match: "Prefix",
							Name:  "query",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "another",
							Value: "two",
						},
					},
				},
				service: structs.HTTPService{
					Name: "service1",
				},
			},
			want: "my-listener.route-name./admin.h1-one.h2-two.GET.query-one.another-two.service1",
		},
		"match with no header matches": {
			args: args{
				listener: structs.APIGatewayListener{
					Name: "my-listener",
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route-name",
				},
				match: structs.HTTPMatch{
					Method: "GET",
					Path: structs.HTTPPathMatch{
						Match: "Prefix",
						Value: "/admin",
					},
					Query: []structs.HTTPQueryMatch{
						{
							Match: "Prefix",
							Name:  "query",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "another",
							Value: "two",
						},
					},
				},
				service: structs.HTTPService{
					Name: "service1",
				},
			},
			want: "my-listener.route-name./admin.GET.query-one.another-two.service1",
		},
		"no listener name give": {
			args: args{
				listener: structs.APIGatewayListener{},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route-name",
				},
				match: structs.HTTPMatch{
					Headers: []structs.HTTPHeaderMatch{
						{
							Match: "Prefix",
							Name:  "h1",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "h2",
							Value: "two",
						},
					},
					Method: "GET",
					Path: structs.HTTPPathMatch{
						Match: "Prefix",
						Value: "/admin",
					},
					Query: []structs.HTTPQueryMatch{
						{
							Match: "Prefix",
							Name:  "query",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "another",
							Value: "two",
						},
					},
				},
				service: structs.HTTPService{
					Name: "service1",
				},
			},
			want: "route-name./admin.h1-one.h2-two.GET.query-one.another-two.service1",
		},
		"no path match": {
			args: args{
				listener: structs.APIGatewayListener{
					Name: "my-listener",
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route-name",
				},
				match: structs.HTTPMatch{
					Headers: []structs.HTTPHeaderMatch{
						{
							Match: "Prefix",
							Name:  "h1",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "h2",
							Value: "two",
						},
					},
					Method: "GET",
					Query: []structs.HTTPQueryMatch{
						{
							Match: "Prefix",
							Name:  "query",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "another",
							Value: "two",
						},
					},
				},
				service: structs.HTTPService{
					Name: "service1",
				},
			},
			want: "my-listener.route-name.h1-one.h2-two.GET.query-one.another-two.service1",
		},
		"no query matches": {
			args: args{
				listener: structs.APIGatewayListener{
					Name: "my-listener",
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route-name",
				},
				match: structs.HTTPMatch{
					Headers: []structs.HTTPHeaderMatch{
						{
							Match: "Prefix",
							Name:  "h1",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "h2",
							Value: "two",
						},
					},
					Method: "GET",
					Path: structs.HTTPPathMatch{
						Match: "Prefix",
						Value: "/admin",
					},
				},
				service: structs.HTTPService{
					Name: "service1",
				},
			},
			want: "my-listener.route-name./admin.h1-one.h2-two.GET.service1",
		},
		"no method match": {
			args: args{
				listener: structs.APIGatewayListener{
					Name: "my-listener",
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route-name",
				},
				match: structs.HTTPMatch{
					Headers: []structs.HTTPHeaderMatch{
						{
							Match: "Prefix",
							Name:  "h1",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "h2",
							Value: "two",
						},
					},
					Path: structs.HTTPPathMatch{
						Match: "Prefix",
						Value: "/admin",
					},
					Query: []structs.HTTPQueryMatch{
						{
							Match: "Prefix",
							Name:  "query",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "another",
							Value: "two",
						},
					},
				},
				service: structs.HTTPService{
					Name: "service1",
				},
			},
			want: "my-listener.route-name./admin.h1-one.h2-two.query-one.another-two.service1",
		},
		"no match criteria": {
			args: args{
				listener: structs.APIGatewayListener{
					Name: "my-listener",
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route-name",
				},
				match: structs.HTTPMatch{
					Headers: []structs.HTTPHeaderMatch{
						{
							Match: "Prefix",
							Name:  "h1",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "h2",
							Value: "two",
						},
					},
					Method: "GET",
					Path: structs.HTTPPathMatch{
						Match: "Prefix",
						Value: "/admin",
					},
					Query: []structs.HTTPQueryMatch{
						{
							Match: "Prefix",
							Name:  "query",
							Value: "one",
						},
						{
							Match: "Exact",
							Name:  "another",
							Value: "two",
						},
					},
				},
				service: structs.HTTPService{
					Name: "service1",
				},
			},
			want: "my-listener.route-name./admin.h1-one.h2-two.GET.query-one.another-two.service1",
		},
	}
	for name, tt := range tests {
		tt := tt
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := keyForRoute(tt.args.listener, tt.args.route, tt.args.match, tt.args.service.Name); got != tt.want {
				t.Errorf("keyForRoute() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGatewayAuthFilterBuilder_makeGatewayAuthFilters(t *testing.T) {
	tests := map[string]struct {
		listener       structs.APIGatewayListener
		routes         []*structs.HTTPRouteConfigEntry
		providers      map[string]*structs.JWTProviderConfigEntry
		envoyProviders map[string]*envoy_http_jwt_authn_v3.JwtProvider
	}{
		"override-and-defaults-nothing-on-route": {
			listener: structs.APIGatewayListener{
				Override: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
							{
								Name: "okta",
							},
						},
					},
				},
				Default: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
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
			routes: []*structs.HTTPRouteConfigEntry{{}},
			providers: map[string]*structs.JWTProviderConfigEntry{
				"okta": {
					Kind: structs.JWTProvider,
					Name: "okta",
					JSONWebKeySet: &structs.JSONWebKeySet{
						Remote: &structs.RemoteJWKS{
							URI: "okta.com",
						},
					},
					Issuer: "okta",
				},
			},
			envoyProviders: map[string]*envoy_http_jwt_authn_v3.JwtProvider{
				"okta": {
					Issuer:    "okta",
					Audiences: []string{},
					JwksSourceSpecifier: &envoy_http_jwt_authn_v3.JwtProvider_RemoteJwks{
						RemoteJwks: &envoy_http_jwt_authn_v3.RemoteJwks{
							HttpUri: &corev3.HttpUri{
								Uri: "okta.com",
							},
						},
					},
				},
			},
		},
		"override-and-defaults-and-filter-on-rule-of-route-one-backend": {
			listener: structs.APIGatewayListener{
				Override: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
							{
								Name: "okta",
							},
						},
					},
				},
				Default: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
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
			routes: []*structs.HTTPRouteConfigEntry{
				{
					Name: "my-route",
					Rules: []structs.HTTPRouteRule{
						{
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: "Prefix",
										Value: "/bender",
									},
								},
							},
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"aud"},
													Value: "something",
												},
											},
										},
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "bender",
								},
							},
						},
					},
				},
			},
			providers: map[string]*structs.JWTProviderConfigEntry{
				"okta": {
					Kind: structs.JWTProvider,
					Name: "okta",
					JSONWebKeySet: &structs.JSONWebKeySet{
						Remote: &structs.RemoteJWKS{
							URI: "okta.com",
						},
					},
					Issuer: "okta",
				},
			},
			envoyProviders: map[string]*envoy_http_jwt_authn_v3.JwtProvider{
				"okta": {
					Issuer:    "okta",
					Audiences: []string{},
					JwksSourceSpecifier: &envoy_http_jwt_authn_v3.JwtProvider_RemoteJwks{
						RemoteJwks: &envoy_http_jwt_authn_v3.RemoteJwks{
							HttpUri: &corev3.HttpUri{
								Uri: "okta.com",
							},
						},
					},
				},
			},
		},
		"override-and-defaults-and-filter-on-rule-of-route-multiple-backend": {
			listener: structs.APIGatewayListener{
				Override: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
							{
								Name: "okta",
							},
						},
					},
				},
				Default: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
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
			routes: []*structs.HTTPRouteConfigEntry{
				{
					Name: "my-route",
					Rules: []structs.HTTPRouteRule{
						{
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: "Prefix",
										Value: "/bender",
									},
								},
							},
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"aud"},
													Value: "something",
												},
											},
										},
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "bender",
								},
								{
									Name: "zoidberg",
								},
							},
						},
					},
				},
			},
			providers: map[string]*structs.JWTProviderConfigEntry{
				"okta": {
					Kind: structs.JWTProvider,
					Name: "okta",
					JSONWebKeySet: &structs.JSONWebKeySet{
						Remote: &structs.RemoteJWKS{
							URI: "okta.com",
						},
					},
					Issuer: "okta",
				},
			},
			envoyProviders: map[string]*envoy_http_jwt_authn_v3.JwtProvider{
				"okta": {
					Issuer:    "okta",
					Audiences: []string{},
					JwksSourceSpecifier: &envoy_http_jwt_authn_v3.JwtProvider_RemoteJwks{
						RemoteJwks: &envoy_http_jwt_authn_v3.RemoteJwks{
							HttpUri: &corev3.HttpUri{
								Uri: "okta.com",
							},
						},
					},
				},
			},
		},
		"override-and-defaults-and-filter-on-rule-and-on-one-route-multiple-backend": {
			listener: structs.APIGatewayListener{
				Override: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
							{
								Name: "okta",
							},
						},
					},
				},
				Default: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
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
			routes: []*structs.HTTPRouteConfigEntry{
				{
					Name: "my-route",
					Rules: []structs.HTTPRouteRule{
						{
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: "Prefix",
										Value: "/bender",
									},
								},
							},
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"aud"},
													Value: "something",
												},
											},
										},
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "bender",
									Filters: structs.HTTPFilters{
										JWT: &structs.JWTFilter{
											Providers: []*structs.APIGatewayJWTProvider{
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
								{
									Name: "zoidberg",
								},
							},
						},
					},
				},
			},
			providers: map[string]*structs.JWTProviderConfigEntry{
				"okta": {
					Kind: structs.JWTProvider,
					Name: "okta",
					JSONWebKeySet: &structs.JSONWebKeySet{
						Remote: &structs.RemoteJWKS{
							URI: "okta.com",
						},
					},
					Issuer: "okta",
				},
			},
			envoyProviders: map[string]*envoy_http_jwt_authn_v3.JwtProvider{
				"okta": {
					Issuer:    "okta",
					Audiences: []string{},
					JwksSourceSpecifier: &envoy_http_jwt_authn_v3.JwtProvider_RemoteJwks{
						RemoteJwks: &envoy_http_jwt_authn_v3.RemoteJwks{
							HttpUri: &corev3.HttpUri{
								Uri: "okta.com",
							},
						},
					},
				},
			},
		},
		"override-and-defaults-and-filters-route-multiple-backend-no-matches": {
			listener: structs.APIGatewayListener{
				Override: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
							{
								Name: "okta",
							},
						},
					},
				},
				Default: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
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
			routes: []*structs.HTTPRouteConfigEntry{
				{
					Name: "my-route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"aud"},
													Value: "something",
												},
											},
										},
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "bender",
									Filters: structs.HTTPFilters{
										JWT: &structs.JWTFilter{
											Providers: []*structs.APIGatewayJWTProvider{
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
								{
									Name: "zoidberg",
								},
							},
						},
					},
				},
			},
			providers: map[string]*structs.JWTProviderConfigEntry{
				"okta": {
					Kind: structs.JWTProvider,
					Name: "okta",
					JSONWebKeySet: &structs.JSONWebKeySet{
						Remote: &structs.RemoteJWKS{
							URI: "okta.com",
						},
					},
					Issuer: "okta",
				},
			},
			envoyProviders: map[string]*envoy_http_jwt_authn_v3.JwtProvider{
				"okta": {
					Issuer:    "okta",
					Audiences: []string{},
					JwksSourceSpecifier: &envoy_http_jwt_authn_v3.JwtProvider_RemoteJwks{
						RemoteJwks: &envoy_http_jwt_authn_v3.RemoteJwks{
							HttpUri: &corev3.HttpUri{
								Uri: "okta.com",
							},
						},
					},
				},
			},
		},
		"multiple-rules": {
			listener: structs.APIGatewayListener{
				Override: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
							{
								Name: "okta",
							},
						},
					},
				},
				Default: &structs.APIGatewayPolicy{
					JWT: &structs.APIGatewayJWTRequirement{
						Providers: []*structs.APIGatewayJWTProvider{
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
			routes: []*structs.HTTPRouteConfigEntry{
				{
					Name: "my-route",
					Rules: []structs.HTTPRouteRule{
						{
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: "Prefix",
										Value: "/bender",
									},
								},
							},
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
									Providers: []*structs.APIGatewayJWTProvider{
										{
											Name: "okta",
											VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
												{
													Path:  []string{"aud"},
													Value: "something",
												},
											},
										},
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "bender",
									Filters: structs.HTTPFilters{
										JWT: &structs.JWTFilter{
											Providers: []*structs.APIGatewayJWTProvider{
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
								{
									Name: "zoidberg",
								},
							},
						},
						{
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: "Prefix",
										Value: "/nibbler",
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "nibbler",
								},
							},
						},
					},
				},
			},
			providers: map[string]*structs.JWTProviderConfigEntry{
				"okta": {
					Kind: structs.JWTProvider,
					Name: "okta",
					JSONWebKeySet: &structs.JSONWebKeySet{
						Remote: &structs.RemoteJWKS{
							URI: "okta.com",
						},
					},
					Issuer: "okta",
				},
			},
			envoyProviders: map[string]*envoy_http_jwt_authn_v3.JwtProvider{
				"okta": {
					Issuer:    "okta",
					Audiences: []string{},
					JwksSourceSpecifier: &envoy_http_jwt_authn_v3.JwtProvider_RemoteJwks{
						RemoteJwks: &envoy_http_jwt_authn_v3.RemoteJwks{
							HttpUri: &corev3.HttpUri{
								Uri: "okta.com",
							},
						},
					},
				},
			},
		},
	}
	for name, tt := range tests {
		tt := tt
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := &GatewayAuthFilterBuilder{
				listener:       tt.listener,
				routes:         tt.routes,
				providers:      tt.providers,
				envoyProviders: tt.envoyProviders,
			}
			got, err := g.makeGatewayAuthFilters()
			require.NoError(t, err)
			jwtFilter, rbacFilter := got[0], got[1]
			jwtJSON := protoToJSON(t, jwtFilter)
			require.JSONEq(
				t,
				goldenSimple(t, filepath.Join("gw_jwt_authn", fmt.Sprintf("%s-jwt_json", name)), jwtJSON),
				jwtJSON,
			)

			rbacJSON := protoToJSON(t, rbacFilter)
			require.JSONEq(
				t,
				goldenSimple(t, filepath.Join("gw_jwt_authn", fmt.Sprintf("%s-rbac_json", name)), rbacJSON),
				rbacJSON,
			)
		})
	}
}
