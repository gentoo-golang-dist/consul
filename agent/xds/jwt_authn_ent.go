//go:build consulent

package xds

import (
	"fmt"
	"strings"

	envoy_rbac_v3 "github.com/envoyproxy/go-control-plane/envoy/config/rbac/v3"
	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_http_jwt_authn_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/jwt_authn/v3"
	envoy_http_rbac_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/rbac/v3"
	envoy_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	"google.golang.org/protobuf/proto"

	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-hclog"
)

var defaultRouteMatch = &envoy_route_v3.RouteMatch{
	PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{Prefix: "/"},
}

type GatewayAuthFilterBuilder struct {
	listener       structs.APIGatewayListener
	routes         []*structs.HTTPRouteConfigEntry
	providers      map[string]*structs.JWTProviderConfigEntry
	envoyProviders map[string]*envoy_http_jwt_authn_v3.JwtProvider
}

func (g *GatewayAuthFilterBuilder) makeGatewayAuthFilters() ([]*envoy_http_v3.HttpFilter, error) {
	// 3 is the number of sections in the JWT config hierarchy:
	// - Override on the listener
	// - Route config
	// - Default on the listener
	// we use a slice rather than a fixed length array so we can utilize the `flattenJWTProviders` function to flatten
	// provider information from the service level jwt config on a route rule with the rule level jwt config
	providersToFlatten := make([][]*structs.APIGatewayJWTProvider, 3)

	if g.listener.Override != nil && g.listener.Override.JWT != nil && g.listener.Override.JWT.Providers != nil {
		providersToFlatten[0] = g.listener.Override.JWT.Providers
	}

	if g.listener.Default != nil && g.listener.Default.JWT != nil && g.listener.Default.JWT.Providers != nil {
		providersToFlatten[2] = g.listener.Default.JWT.Providers
	}

	flatProviders := flattenProviders(providersToFlatten...)

	envoyJwtAuth, err := g.makeGatewayJWTAuthFilter(flatProviders)
	if err != nil {
		return nil, err
	}

	ruleMap, err := g.buildRequirementMap(providersToFlatten)
	if err != nil {
		return nil, err
	}
	envoyJwtAuth.RequirementMap = ruleMap

	envoyRbacRule, err := g.makeGatewayRBACFilter(flatProviders)
	if err != nil {
		return nil, err
	}

	jwtHTTPFilter, err := makeEnvoyHTTPFilter(jwtEnvoyFilter, envoyJwtAuth)
	if err != nil {
		return nil, err
	}

	rbacHTTPFilter, err := makeEnvoyHTTPFilter(envoyHTTPRBACFilterKey, envoyRbacRule)
	if err != nil {
		return nil, err
	}

	return []*envoy_http_v3.HttpFilter{jwtHTTPFilter, rbacHTTPFilter}, nil
}

// makeGatewayJWTAuthFilter builds jwt filter for envoy. It limits its use to referenced provider rather than every provider.
//
// Eg. If you have three providers: okta, auth0 and fusionAuth and only okta is referenced in your rules, then this
// will create a jwt-auth filter containing just okta in the list of providers.
func (g *GatewayAuthFilterBuilder) makeGatewayJWTAuthFilter(flatProviders []*structs.APIGatewayJWTProvider) (*envoy_http_jwt_authn_v3.JwtAuthentication, error) {
	var filters []*envoy_http_jwt_authn_v3.JwtRequirement

	rules := make([]*envoy_http_jwt_authn_v3.RequirementRule, 0)

	gwFilter, err := g.buildFilter(flatProviders)
	if err != nil {
		return nil, err
	}
	filters = append(filters, gwFilter...)
	rules = append(rules, &envoy_http_jwt_authn_v3.RequirementRule{
		RequirementType: makeJWTRequirementRule(andJWTRequirements(filters)),
		Match:           defaultRouteMatch,
	})

	return &envoy_http_jwt_authn_v3.JwtAuthentication{
		Providers: g.envoyProviders,
		Rules:     rules,
	}, nil
}

func (g *GatewayAuthFilterBuilder) buildRequirementMap(providers [][]*structs.APIGatewayJWTProvider) (map[string]*envoy_http_jwt_authn_v3.JwtRequirement, error) {
	ruleMap := make(map[string]*envoy_http_jwt_authn_v3.JwtRequirement)
	for _, route := range g.routes {
		for _, rule := range route.Rules {
			if rule.Filters.JWT != nil && rule.Filters.JWT.Providers != nil {
				// we can use `[1]` here without fear of panic because the `providers` slice is always initialized with a length of 3
				// in the `makeGatewayJWTAuthFilters` function
				providers[1] = rule.Filters.JWT.Providers
			}

			flatProviders := flattenProviders(providers...)
			if len(rule.Matches) == 0 {
				match := structs.HTTPMatch{}

				err := g.buildRequirementForMatch(providers, route, flatProviders, rule, ruleMap, match)
				if err != nil {
					return nil, err
				}
			}

			for _, match := range rule.Matches {
				err := g.buildRequirementForMatch(providers, route, flatProviders, rule, ruleMap, match)
				if err != nil {
					return nil, err
				}
			}

		}
	}
	return ruleMap, nil
}

func (g *GatewayAuthFilterBuilder) buildRequirementForMatch(
	providers [][]*structs.APIGatewayJWTProvider,
	route *structs.HTTPRouteConfigEntry,
	flatProviders []*structs.APIGatewayJWTProvider,
	rule structs.HTTPRouteRule,
	ruleMap map[string]*envoy_http_jwt_authn_v3.JwtRequirement,
	match structs.HTTPMatch,
) error {
	routeFilter, err := g.buildFilter(flatProviders)
	if err != nil {
		return err
	}

	if routeFilter != nil {
		ruleMap[keyForRoute(g.listener, route, match, "")] = andJWTRequirements(routeFilter)
	}

	// we can use `[1]` here without fear of panic because the `providers` slice is always initialized with a length of 3
	// in the `makeGatewayJWTAuthFilters` function
	routeProviders := providers[1]
	for _, service := range rule.Services {
		if service.Filters.JWT == nil {
			continue
		}
		serviceProviders := service.Filters.JWT.Providers
		if rule.Filters.JWT != nil {
			serviceProviders = flattenProviders(serviceProviders, routeProviders)
		}

		// we can use `[1]` here without fear of panic because the `providers` slice is always initialized with a length of 3
		// in the `makeGatewayJWTAuthFilters` function
		providers[1] = serviceProviders
		routeFlattenedProviders := flattenProviders(providers...)
		routeFilter, err = g.buildFilter(routeFlattenedProviders)

		// we can use `[1]` here without fear of panic because the `providers` slice is always initialized with a length of 3
		// in the `makeGatewayJWTAuthFilters` function
		// put route providers back for next iteration
		providers[1] = routeProviders
		if err != nil {
			return err
		}

		if routeFilter == nil {
			continue
		}

		ruleMap[keyForRoute(g.listener, route, match, service.Name)] = andJWTRequirements(routeFilter)
	}

	// we can use `[1]` here without fear of panic because the `providers` slice is always initialized with a length of 3
	// in the `makeGatewayJWTAuthFilters` function
	providers[1] = routeProviders
	return nil
}

func keyForRoute(listener structs.APIGatewayListener, route *structs.HTTPRouteConfigEntry, match structs.HTTPMatch, serviceName string) string {
	key := ""
	if listener.Name != "" {
		key = listener.Name
	}

	if key == "" {
		key = route.Name
	} else {
		key = fmt.Sprintf("%s.%s", key, route.Name)
	}

	if match.Path.Value != "" {
		key = fmt.Sprintf("%s.%s", key, match.Path.Value)
	}

	for _, hdr := range match.Headers {
		key = fmt.Sprintf("%s.%s-%s", key, hdr.Name, hdr.Value)
	}

	if match.Method != "" {
		key = fmt.Sprintf("%s.%s", key, match.Method)
	}

	for _, query := range match.Query {
		key = fmt.Sprintf("%s.%s-%s", key, query.Name, query.Value)
	}

	if serviceName != "" {
		key = fmt.Sprintf("%s.%s", key, serviceName)
	}
	return key
}

func (g *GatewayAuthFilterBuilder) buildFilter(jwtProviders []*structs.APIGatewayJWTProvider) ([]*envoy_http_jwt_authn_v3.JwtRequirement, error) {
	var jwtRequirements []*envoy_http_jwt_authn_v3.JwtRequirement
	for _, p := range jwtProviders {
		providerName := p.Name

		providerCE, ok := g.providers[providerName]
		if !ok {
			return nil, fmt.Errorf("provider specified in intention does not exist. Provider name: %s", providerName)
		}

		envoyCfg, err := buildJWTProviderConfig(providerCE)
		if err != nil {
			return nil, err
		}

		g.envoyProviders[providerName] = envoyCfg
		reqs := providerToJWTRequirement(providerCE)
		jwtRequirements = append(jwtRequirements, reqs)
	}

	if len(jwtRequirements) == 0 {
		return nil, nil
	}
	return jwtRequirements, nil
}

// makeRBACGatewayHTTPFilter constructs the JWT RBAC filter for a Gateway Listener
func (g *GatewayAuthFilterBuilder) makeGatewayRBACFilter(flatProviders []*structs.APIGatewayJWTProvider) (*envoy_http_rbac_v3.RBAC, error) {
	rbac := &envoy_rbac_v3.RBAC{
		Action:   envoy_rbac_v3.RBAC_ALLOW,
		Policies: make(map[string]*envoy_rbac_v3.Policy),
	}

	policy, err := buildPolicy(g.providers, flatProviders)
	if err != nil {
		return nil, err
	}

	if policy == nil {
		return nil, nil
	}

	rbac.Policies["gateway-policy"] = policy

	cfg := &envoy_http_rbac_v3.RBAC{
		Rules: rbac,
	}

	return cfg, nil
}

func buildPolicy(
	providerMap map[string]*structs.JWTProviderConfigEntry,
	providers []*structs.APIGatewayJWTProvider,
) (*envoy_rbac_v3.Policy, error) {
	var jwts []*JWTInfo
	var jwtPerms []*envoy_rbac_v3.Permission

	if len(providers) == 0 {
		return nil, nil
	}

	// convert GW JWTProvider into IntentionJWTProvider to take advantage of existing code paths
	for _, prov := range providers {
		jwtProvider, ok := providerMap[prov.Name]

		if !ok {
			return nil, fmt.Errorf("provider specified in intention does not exist. Provider name: %s", prov.Name)
		}
		intentionProvider := &structs.IntentionJWTProvider{}
		intentionProvider.Name = prov.Name
		intentionProvider.VerifyClaims = make([]*structs.IntentionJWTClaimVerification, len(prov.VerifyClaims))
		for i, claim := range prov.VerifyClaims {
			intentionClaim := &structs.IntentionJWTClaimVerification{Value: claim.Value}
			intentionClaim.Path = make([]string, len(claim.Path))
			copy(intentionClaim.Path, claim.Path)
			intentionProvider.VerifyClaims[i] = intentionClaim
		}
		jwts = append(jwts, newJWTInfo(intentionProvider, jwtProvider))
	}

	var principal *envoy_rbac_v3.Principal
	principal = addJWTPrincipal(principal, jwts)

	for _, info := range jwts {
		payloadKey := buildPayloadInMetadataKey(info.Provider.Name)
		claimsPermission := jwtInfosToPermission(info.Provider.VerifyClaims, payloadKey)
		issuerPermission := segmentToPermission(pathToSegments([]string{"iss"}, payloadKey), info.Issuer)
		permissions := []*envoy_rbac_v3.Permission{
			issuerPermission, claimsPermission,
		}

		perm := andPermissions(permissions)
		jwtPerms = append(jwtPerms, perm)
	}

	policy := &envoy_rbac_v3.Policy{
		Principals:  make([]*envoy_rbac_v3.Principal, 0),
		Permissions: make([]*envoy_rbac_v3.Permission, 0),
	}

	jwtPerm := andPermissions(jwtPerms)

	policy.Principals = append(policy.Principals, principal)
	policy.Permissions = append(policy.Permissions, jwtPerm)

	return policy, nil
}

// flattenProviders takes a map of section (override, route extension, default) and flattens them down to a single
// slice of jwt providers with override values taking precedence over route extension values which takes precedence over
// defaults
func flattenProviders(providers ...[]*structs.APIGatewayJWTProvider) []*structs.APIGatewayJWTProvider {
	flatProviders := make([]*structs.APIGatewayJWTProvider, 0)
	// this maps a provider name to a map of key (claim path joined on ".") to claim value to allow
	// us to condense claims
	providerMap := make(map[string]map[string]string)

	for i := len(providers) - 1; i >= 0; i-- {
		if providers[i] == nil {
			continue
		}
		providerList := providers[i]
		for _, provider := range providerList {
			if _, ok := providerMap[provider.Name]; ok {
				for _, claim := range provider.VerifyClaims {
					providerMap[provider.Name][strings.Join(claim.Path, ".")] = claim.Value
				}
				continue
			}

			claims := make(map[string]string)
			for _, claim := range provider.VerifyClaims {
				claims[strings.Join(claim.Path, ".")] = claim.Value
			}
			providerMap[provider.Name] = claims
		}
	}

	for providerName, claims := range providerMap {
		provider := &structs.APIGatewayJWTProvider{
			Name:         providerName,
			VerifyClaims: make([]*structs.APIGatewayJWTClaimVerification, 0),
		}
		for claimKey, value := range claims {
			newClaim := &structs.APIGatewayJWTClaimVerification{
				Path:  strings.Split(claimKey, "."),
				Value: value,
			}
			provider.VerifyClaims = append(provider.VerifyClaims, newClaim)
		}
		flatProviders = append(flatProviders, provider)
	}

	return flatProviders
}

func makeAPIGatewayJWKClusters(logger hclog.Logger, cfgSnap *proxycfg.ConfigSnapshot) []proto.Message {
	clusters := make([]proto.Message, 0, len(cfgSnap.JWTProviders))

	// add clusters for jwt-providers
	for _, prov := range cfgSnap.JWTProviders {
		// skip cluster creation for local providers
		if prov.JSONWebKeySet == nil || prov.JSONWebKeySet.Remote == nil {
			continue
		}

		cluster, err := makeJWTProviderCluster(prov)
		if err != nil {
			logger.Warn("failed to make jwt-provider cluster", "provider name", prov.Name, "error", err)
			continue
		}

		clusters = append(clusters, cluster)
	}
	return clusters
}
