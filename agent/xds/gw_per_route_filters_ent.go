//go:build consulent
// +build consulent

package xds

import (
	"fmt"
	"strings"

	envoy_rbac_v3 "github.com/envoyproxy/go-control-plane/envoy/config/rbac/v3"
	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_http_jwt_authn_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/jwt_authn/v3"
	envoy_http_rbac_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/rbac/v3"
	envoy_rbacext_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/rbac/v3"
	envoy_matcher_v3 "github.com/envoyproxy/go-control-plane/envoy/type/matcher/v3"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/hashicorp/consul/agent/structs"
)

// perRouteFilterBuilder is used to construct the map used in the typed per filter config per route
type perRouteFilterBuilder struct {
	providerMap map[string]*structs.JWTProviderConfigEntry
	listener    *structs.APIGatewayListener
	route       *structs.HTTPRouteConfigEntry
}

func matchIsDefaultMatch(match structs.HTTPMatch) bool {
	defaultMatch := structs.HTTPMatch{
		Path: structs.HTTPPathMatch{
			Match: structs.HTTPPathMatchPrefix,
			Value: "/",
		},
	}
	return match.DeepEqual(defaultMatch)
}
func (p perRouteFilterBuilder) matchBelongsToRoute(match structs.HTTPMatch) bool {
	for _, rule := range p.route.Rules {
		if len(rule.Matches) == 0 {
			//if there are no matches on this rule, check default match
			if matchIsDefaultMatch(match) {
				return true
			}
		}

		for _, m := range rule.Matches {
			if m.DeepEqual(match) {
				return true
			}
		}
	}
	return false
}

// buildTypedPerFilterConfig constructs the filter used in the typed per filter config per route
func (p perRouteFilterBuilder) buildTypedPerFilterConfig(match *envoy_route_v3.RouteMatch, routeAction *envoy_route_v3.Route_Route) (map[string]*anypb.Any, error) {
	if p.listener == nil || p.route == nil {
		return nil, nil
	}

	ruleMatch := makeRouteMatchFromEnvoyMatch(match)

	//theres a chance that the discovery chain can pass a match that doesn't belong to the route on the perRouteFilterBuilder
	if !p.matchBelongsToRoute(ruleMatch) {
		return nil, nil
	}

	for _, rule := range p.route.Rules {
		rule := rule
		switch routeAction.Route.GetClusterSpecifier().(type) {
		case *envoy_route_v3.RouteAction_Cluster:
			var svc structs.HTTPService

			clusterParts := strings.Split(nameAndNamespaceFromClusterName(routeAction.Route.GetCluster()), ".")
			routeActionServiceName, routeActionServiceNamespace := clusterParts[0], clusterParts[1]
			for _, service := range rule.Services {
				if service.Name == routeActionServiceName && service.NamespaceOrDefault() == routeActionServiceNamespace {
					svc = service
					break
				}
			}
			if svc.Name == "" {
				continue
			}

			consulMatch := structs.HTTPMatch{}
			for _, m := range rule.Matches {
				if m.DeepEqual(ruleMatch) {
					consulMatch = m
					break
				}
			}
			return p.buildSingleBackendConfig(consulMatch, routeAction, rule, svc)
		case *envoy_route_v3.RouteAction_WeightedClusters:
			consulMatch := structs.HTTPMatch{}
			for _, m := range rule.Matches {
				if m.DeepEqual(ruleMatch) {
					consulMatch = m
					break
				}
			}
			return p.buildMultipleBackendConfig(consulMatch, routeAction, rule)

		}
	}
	return nil, nil
}

func (p perRouteFilterBuilder) buildMultipleBackendConfig(m structs.HTTPMatch, routeAction *envoy_route_v3.Route_Route, rule structs.HTTPRouteRule) (map[string]*anypb.Any, error) {
	clusterMap := make(map[string]*envoy_route_v3.WeightedCluster_ClusterWeight)
	for _, cluster := range routeAction.Route.GetWeightedClusters().Clusters {
		// this takes a cluster name in the form of SERVICENAME.NAMESPACE.DATACENTER.MORE.CONSUL.SPECIFIC.STUFF and takes the first two
		// parts (service name and namespace) and uses that as the key for the cluster map
		name := nameAndNamespaceFromClusterName(cluster.Name)
		clusterMap[name] = cluster
	}

	for _, service := range rule.Services {
		if service.Filters.JWT == nil {
			continue
		}

		clusterTypeFilter, err := p.buildSingleBackendConfig(m, routeAction, rule, service)
		if err != nil {
			return nil, err
		}

		if clusterTypeFilter == nil {
			continue
		}

		clusterMap[fmt.Sprintf("%s.%s", service.Name, service.NamespaceOrDefault())].TypedPerFilterConfig = clusterTypeFilter
	}

	return p.buildSingleBackendConfig(m, routeAction, rule, structs.HTTPService{})
}

func (p perRouteFilterBuilder) buildSingleBackendConfig(m structs.HTTPMatch, routeAction *envoy_route_v3.Route_Route, rule structs.HTTPRouteRule, service structs.HTTPService) (map[string]*anypb.Any, error) {
	filter := make(map[string]*anypb.Any)
	ruleJWTFilter := rule.Filters.JWT

	if ruleJWTFilter == nil {
		return nil, nil
	}

	serviceName := ""
	if service.Filters.JWT != nil {
		serviceName = service.Name
	}

	jwtFilter, err := p.makeJWTPerRouteConfigs(m, serviceName)

	if err != nil {
		return nil, err
	}

	if jwtFilter != nil {
		filter[jwtEnvoyFilter] = jwtFilter
	}

	routeProviders := rule.Filters.JWT.Providers
	if service.Filters.JWT != nil {
		routeProviders = flattenProviders(service.Filters.JWT.Providers, rule.Filters.JWT.Providers)
	}

	rbacFilter, err := p.makeRBACPerRouteHTTPFilter(m, routeProviders, keyForRoute(*p.listener, p.route, m, service.Name))
	if err != nil {
		return nil, err
	}

	if rbacFilter != nil {
		filter[envoyHTTPRBACFilterKey] = rbacFilter
	}
	return filter, nil
}

// makeJWTPerRouteConfigs handles creating the PerRoute JWT configuration
func (p perRouteFilterBuilder) makeJWTPerRouteConfigs(match structs.HTTPMatch, serviceName string) (*anypb.Any, error) {
	config := &envoy_http_jwt_authn_v3.PerRouteConfig{
		RequirementSpecifier: &envoy_http_jwt_authn_v3.PerRouteConfig_RequirementName{
			RequirementName: keyForRoute(*p.listener, p.route, match, serviceName),
		},
	}

	jwtPB, err := anypb.New(config)
	if err != nil {
		return nil, err
	}

	jwtPB.TypeUrl = "type.googleapis.com/envoy.extensions.filters.http.jwt_authn.v3.PerRouteConfig"
	val, err := proto.Marshal(config)
	if err != nil {
		return nil, err
	}
	jwtPB.Value = val
	return jwtPB, nil
}

// makeRBACPerRouteHTTPFilter handles creating the PerRoute RBAC configuration
func (p perRouteFilterBuilder) makeRBACPerRouteHTTPFilter(match structs.HTTPMatch, providers []*structs.APIGatewayJWTProvider, routeKey string) (*anypb.Any, error) {
	rbac := &envoy_rbac_v3.RBAC{
		Action:   envoy_rbac_v3.RBAC_ALLOW,
		Policies: make(map[string]*envoy_rbac_v3.Policy),
	}
	providersToFlatten := make([][]*structs.APIGatewayJWTProvider, 3) // 3 is the number of sections

	if p.listener.Override != nil && p.listener.Override.JWT != nil && p.listener.Override.JWT.Providers != nil {
		providersToFlatten[0] = p.listener.Override.JWT.Providers
	}

	if p.listener.Default != nil && p.listener.Default.JWT != nil && p.listener.Default.JWT.Providers != nil {
		providersToFlatten[2] = p.listener.Default.JWT.Providers
	}

	providersToFlatten[1] = providers
	flatProviders := flattenProviders(providersToFlatten...)

	routePolicy, err := buildPolicy(p.providerMap, flatProviders)
	if err != nil {
		return nil, err
	}

	if routePolicy == nil {
		return nil, nil
	}
	rbac.Policies[routeKey] = routePolicy

	cfg := &envoy_rbacext_v3.RBACPerRoute{
		Rbac: &envoy_http_rbac_v3.RBAC{
			Rules: rbac,
		},
	}

	rbacPB, err := anypb.New(cfg)
	if err != nil {
		return nil, err
	}

	rbacPB.TypeUrl = "type.googleapis.com/envoy.extensions.filters.http.rbac.v3.RBACPerRoute"
	val, err := proto.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	rbacPB.Value = val

	return rbacPB, nil
}

// makeRouteMatchFromEnvoyMatch translates an envoy route match into a http match
func makeRouteMatchFromEnvoyMatch(match *envoy_route_v3.RouteMatch) structs.HTTPMatch {
	rm := structs.HTTPMatch{}

	switch match.PathSpecifier.(type) {
	case *envoy_route_v3.RouteMatch_Path:
		rm.Path = structs.HTTPPathMatch{
			Match: structs.HTTPPathMatchExact,
			Value: match.GetPath(),
		}
	case *envoy_route_v3.RouteMatch_Prefix:
		rm.Path = structs.HTTPPathMatch{
			Match: structs.HTTPPathMatchPrefix,
			Value: match.GetPrefix(),
		}
	case *envoy_route_v3.RouteMatch_SafeRegex:
		rm.Path = structs.HTTPPathMatch{
			Match: structs.HTTPPathMatchRegularExpression,
			Value: match.GetSafeRegex().GetRegex(),
		}
	default:
		rm.Path = structs.HTTPPathMatch{
			Match: structs.HTTPPathMatchPrefix,
			Value: "/",
		}
	}

	var methodMatcher *envoy_route_v3.HeaderMatcher

	rm.Headers = make([]structs.HTTPHeaderMatch, 0, len(match.GetHeaders()))
	if len(match.GetHeaders()) > 0 {
		for _, hdr := range match.Headers {
			hdr := hdr
			if hdr.GetName() == ":method" {
				methodMatcher = hdr
				continue
			}
			rh := structs.HTTPHeaderMatch{
				Name: hdr.GetName(),
			}
			switch hdr.GetHeaderMatchSpecifier().(type) {
			case *envoy_route_v3.HeaderMatcher_StringMatch:
				rh.Match, rh.Value = handleStringMatch(hdr)
			case *envoy_route_v3.HeaderMatcher_PresentMatch:
				rh.Match = structs.HTTPHeaderMatchPresent
			default:
				continue // skip this impossible situation
			}

			rm.Headers = append(rm.Headers, rh)
		}
	}

	if methodMatcher != nil {
		rm.Method = getMethodFromHeader(methodMatcher)
	}

	rm.Query = make([]structs.HTTPQueryMatch, 0, len(match.GetQueryParameters()))
	if len(match.GetQueryParameters()) > 0 {
		for _, eqpm := range match.GetQueryParameters() {
			rqpm := structs.HTTPQueryMatch{
				Name: eqpm.GetName(),
			}

			switch eqpm.GetQueryParameterMatchSpecifier().(type) {
			case *envoy_route_v3.QueryParameterMatcher_StringMatch:
				v := eqpm.GetStringMatch()
				matchType, value := getQueryValueFromStringMatch(v)
				rqpm.Match = matchType
				rqpm.Value = value
			case *envoy_route_v3.QueryParameterMatcher_PresentMatch:
				rqpm.Match = structs.HTTPQueryMatchPresent
			default:
				continue // skip this impossible situation
			}

			rm.Query = append(rm.Query, rqpm)
		}
	}

	return rm
}

func handleStringMatch(hdr *envoy_route_v3.HeaderMatcher) (structs.HTTPHeaderMatchType, string) {
	stringMatch := hdr.GetStringMatch()
	switch stringMatch.GetMatchPattern().(type) {
	case *envoy_matcher_v3.StringMatcher_Exact:
		return structs.HTTPHeaderMatchExact, stringMatch.GetExact()
	case *envoy_matcher_v3.StringMatcher_Prefix:
		return structs.HTTPHeaderMatchPrefix, stringMatch.GetPrefix()
	case *envoy_matcher_v3.StringMatcher_Suffix:
		return structs.HTTPHeaderMatchSuffix, stringMatch.GetSuffix()
	case *envoy_matcher_v3.StringMatcher_SafeRegex:
		return structs.HTTPHeaderMatchRegularExpression, stringMatch.GetSafeRegex().GetRegex()
	default:
		// should be unreachable as these are the only types we support
		return "", ""
	}
}

// getMethodFromHeader translates a header matcher that is for the header into a method match
func getMethodFromHeader(methodMatcher *envoy_route_v3.HeaderMatcher) structs.HTTPMatchMethod {
	switch methodMatcher.GetStringMatch().GetSafeRegex().GetRegex() {
	case string(structs.HTTPMatchMethodConnect):
		return structs.HTTPMatchMethodConnect
	case string(structs.HTTPMatchMethodDelete):
		return structs.HTTPMatchMethodDelete
	case string(structs.HTTPMatchMethodGet):
		return structs.HTTPMatchMethodGet
	case string(structs.HTTPMatchMethodHead):
		return structs.HTTPMatchMethodHead
	case string(structs.HTTPMatchMethodOptions):
		return structs.HTTPMatchMethodOptions
	case string(structs.HTTPMatchMethodPatch):
		return structs.HTTPMatchMethodPatch
	case string(structs.HTTPMatchMethodPut):
		return structs.HTTPMatchMethodPut
	case string(structs.HTTPMatchMethodPost):
		return structs.HTTPMatchMethodPost
	case string(structs.HTTPMatchMethodTrace):
		return structs.HTTPMatchMethodTrace
	default:
		return structs.HTTPMatchMethodAll

	}
}

// getQueryValueFromStringMatch converts an envoy string matcher to an http query match type
func getQueryValueFromStringMatch(v *envoy_matcher_v3.StringMatcher) (structs.HTTPQueryMatchType, string) {
	switch v.GetMatchPattern().(type) {
	case *envoy_matcher_v3.StringMatcher_Exact:
		return structs.HTTPQueryMatchExact, v.GetExact()
	case *envoy_matcher_v3.StringMatcher_SafeRegex:
		return structs.HTTPQueryMatchRegularExpression, v.GetSafeRegex().GetRegex()
	default:
		return "", ""
	}
}

// nameAndNamespaceFromClusterName takes a cluster name in the form of SERVICENAME.NAMESPACE.DATACENTER.MORE.CONSUL.SPECIFIC.STUFF and takes the first two
// parts (service name and namespace) and uses that as the key for the cluster map
func nameAndNamespaceFromClusterName(clusterName string) string {
	sep := "."
	pieces := make([]string, 2)
	var txt string

	for i := 0; i < 2; i++ {
		txt, clusterName, _ = strings.Cut(clusterName, sep)
		pieces[i] = txt
	}

	return strings.Join(pieces, ".")
}
