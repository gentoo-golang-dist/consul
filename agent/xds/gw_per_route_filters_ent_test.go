//go:build consulent
// +build consulent

package xds

import (
	"fmt"
	"path/filepath"
	"testing"

	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/hashicorp/consul/agent/structs"
)

func Test_perRouteFilterBuilder_buildTypedPerFilterConfig(t *testing.T) {
	type fields struct {
		providerMap map[string]*structs.JWTProviderConfigEntry
		listener    *structs.APIGatewayListener
		route       *structs.HTTPRouteConfigEntry
	}
	type args struct {
		match       *envoy_route_v3.RouteMatch
		routeAction *envoy_route_v3.Route_Route
	}
	tests := map[string]struct {
		fields  fields
		args    args
		want    map[string]*anypb.Any
		wantErr bool
	}{
		"single-backend-JWT-only-on-rule-filter-no-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/",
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
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
							Cluster: "bender.default.dc1.somethingelse.consul",
						},
					},
				},
			},
		},
		"multiple-backend-JWT-only-on-rule-filter-no-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/",
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "bender",
								},
								{
									Name: "nibbler",
								},
							},
						},
					},
				},
			},
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_WeightedClusters{
							WeightedClusters: &envoy_route_v3.WeightedCluster{
								Clusters: []*envoy_route_v3.WeightedCluster_ClusterWeight{
									{
										Name:                 "bender.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
									{
										Name:                 "nibbler.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
								},
							},
						},
					},
				},
			},
		},
		"single-backend-JWT-on-rule-and-on-backend-no-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/",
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
								},
							},
						},
					},
				},
			},
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
							Cluster: "bender.default.dc1.somethingelse.consul",
						},
					},
				},
			},
		},

		"multiple-backend-JWT-on-rule-and-one-backend-no-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/",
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
								},
								{
									Name: "nibbler",
								},
							},
						},
					},
				},
			},
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_WeightedClusters{
							WeightedClusters: &envoy_route_v3.WeightedCluster{
								Clusters: []*envoy_route_v3.WeightedCluster_ClusterWeight{
									{
										Name:                 "bender.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
									{
										Name:                 "nibbler.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
								},
							},
						},
					},
				},
			},
		},
		"single-backend-JWT-only-on-rule-filter-with-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/bender",
									},
								},
							},
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Services: []structs.HTTPService{
								{
									Name: "bender",
								},
							},
						},
					},
				},
			},
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/bender",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
							Cluster: "bender.default.dc1.somethingelse.consul",
						},
					},
				},
			},
		},
		"multiple-backend-JWT-only-on-rule-filter-with-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/bender",
									},
								},
							},
							Services: []structs.HTTPService{
								{
									Name: "bender",
								},
								{
									Name: "nibbler",
								},
							},
						},
					},
				},
			},
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/bender",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_WeightedClusters{
							WeightedClusters: &envoy_route_v3.WeightedCluster{
								Clusters: []*envoy_route_v3.WeightedCluster_ClusterWeight{
									{
										Name:                 "bender.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
									{
										Name:                 "nibbler.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
								},
							},
						},
					},
				},
			},
		},
		"single-backend-JWT-on-rule-and-on-backend-with-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/bender",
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
													Name: "local",
													VerifyClaims: []*structs.APIGatewayJWTClaimVerification{
														{
															Path:  []string{"role"},
															Value: "another",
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
				},
			},
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/bender",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
							Cluster: "bender.default.dc1.somethingelse.consul",
						},
					},
				},
			},
		},

		"multiple-backend-JWT-on-rule-and-one-backend-match": {
			fields: fields{
				providerMap: map[string]*structs.JWTProviderConfigEntry{
					"local": {
						Name:   "local",
						Issuer: "local",
					},
				},
				listener: &structs.APIGatewayListener{
					Name: "l1",
					Override: &structs.APIGatewayPolicy{
						JWT: &structs.APIGatewayJWTRequirement{
							Providers: []*structs.APIGatewayJWTProvider{
								{
									Name: "local",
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
											Value: "user",
										},
									},
								},
							},
						},
					},
				},
				route: &structs.HTTPRouteConfigEntry{
					Name: "route",
					Rules: []structs.HTTPRouteRule{
						{
							Filters: structs.HTTPFilters{
								JWT: &structs.JWTFilter{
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
							Matches: []structs.HTTPMatch{
								{
									Path: structs.HTTPPathMatch{
										Match: structs.HTTPPathMatchPrefix,
										Value: "/bender",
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
								},
								{
									Name: "nibbler",
								},
							},
						},
					},
				},
			},
			args: args{
				match: &envoy_route_v3.RouteMatch{
					PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
						Prefix: "/bender",
					},
				},
				routeAction: &envoy_route_v3.Route_Route{
					Route: &envoy_route_v3.RouteAction{
						ClusterSpecifier: &envoy_route_v3.RouteAction_WeightedClusters{
							WeightedClusters: &envoy_route_v3.WeightedCluster{
								Clusters: []*envoy_route_v3.WeightedCluster_ClusterWeight{
									{
										Name:                 "bender.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
									{
										Name:                 "nibbler.default.dc1.somethingelse.consul",
										TypedPerFilterConfig: map[string]*anypb.Any{},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	for name, tt := range tests {
		name := name
		tt := tt
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := perRouteFilterBuilder{
				providerMap: tt.fields.providerMap,
				listener:    tt.fields.listener,
				route:       tt.fields.route,
			}
			got, err := p.buildTypedPerFilterConfig(tt.args.match, tt.args.routeAction)
			require.NoError(t, err)

			rbacJSON := protoToJSON(t, got[envoyHTTPRBACFilterKey])
			require.JSONEq(
				t,
				goldenSimple(t, filepath.Join("gw_per_route_jwt_authn", fmt.Sprintf("%s-rbac_json", name)), rbacJSON),
				rbacJSON,
			)

			jwtJSON := protoToJSON(t, got[jwtEnvoyFilter])
			require.JSONEq(
				t,
				goldenSimple(t, filepath.Join("gw_per_route_jwt_authn", fmt.Sprintf("%s-jwt_json", name)), jwtJSON),
				jwtJSON,
			)

			routeActionJSON := protoToJSON(t, tt.args.routeAction.Route)
			require.JSONEq(
				t,
				goldenSimple(
					t,
					filepath.Join("gw_per_route_jwt_authn", fmt.Sprintf("%s-route-action_json", name)),
					routeActionJSON,
				),
				routeActionJSON,
			)
		})
	}
}

func Test_nameAndNamespaceFromClusterName(t *testing.T) {
	// this is in the form of SERVICENAME.NAMESPACE.DATACENTER.CONSUL.SPECIFIC.STUFF
	clusterName := "bender.default.dc1.somethingelse.consul"
	want := "bender.default"
	t.Parallel()
	if got := nameAndNamespaceFromClusterName(clusterName); got != want {
		t.Errorf("nameAndNamespaceFromClusterName() = %v, want %v", got, want)
	}
}
