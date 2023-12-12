//go:build consulent

package localratelimiter

import (
	"errors"
	"fmt"
	"time"

	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	envoy_listener_v3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_ratelimit "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/local_ratelimit/v3"
	envoy_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	envoy_matcher_v3 "github.com/envoyproxy/go-control-plane/envoy/type/matcher/v3"
	envoy_type_v3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/hashicorp/go-multierror"
	"github.com/mitchellh/mapstructure"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/envoyextensions/extensioncommon"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
)

const Name = "builtin/rate-limit"

type LocalConfig struct {
	// The average number of requests per second that can be
	// made without being throttled. This field is required
	// if RequestsMaxBurst is set. The allowed number of requests
	// may exceed RequestsPerSecond up to the value specified in
	// RequestsMaxBurst.
	//
	// Internally, this is the refill rate of the token bucket used for rate limiting.
	RequestsPerSecond int

	// The maximum number of requests that can be sent in a burst.
	// Should be equal to or greater than RequestsPerSecond. If unset,
	// defaults to RequestsPerSecond.
	//
	// Internally, this is the maximum size of the token bucket used for rate limiting.
	RequestsMaxBurst int

	// Percentage of requests that ratelimiting
	// should apply to, but not necessarily enforced.
	// Must be between 0 and 100. Defaults to 0.
	RequestsPercentEnabled int

	// Percentage of enabled requests that ratelimiting
	// is applied to. Must be between 0 and 100.
	// Defaults to 0.
	RequestsPercentEnforced int

	// Rate limits applied to specific routes.
	// Overrides any top-level configuration.
	Routes []LocalRouteConfig
}

type LocalRouteConfig struct {
	PathExact  string
	PathPrefix string
	PathRegex  string

	RequestsPerSecond int
	RequestsMaxBurst  int

	RequestsPercentEnabled  int
	RequestsPercentEnforced int
}

type ratelimit struct {
	extensioncommon.BasicExtensionAdapter
	Local LocalConfig
}

var _ extensioncommon.BasicExtension = (*ratelimit)(nil)

// Constructor follows a specific function signature required for the extension registration.
func Constructor(ext api.EnvoyExtension) (extensioncommon.EnvoyExtender, error) {
	var r ratelimit
	if name := ext.Name; name != Name {
		return nil, fmt.Errorf("expected extension name %q but got %q", Name, name)
	}

	if err := r.fromArguments(ext.Arguments); err != nil {
		return nil, err
	}

	return &extensioncommon.BasicEnvoyExtender{
		Extension: &r,
	}, nil
}

func (rl *ratelimit) fromArguments(args map[string]interface{}) error {
	if err := mapstructure.Decode(args, rl); err != nil {
		return fmt.Errorf("error decoding extension arguments: %v", err)
	}
	return rl.validate()
}

func (rl *ratelimit) validate() error {
	var merr error

	// Track if RequestsPerSecond is set in at least one place in the config
	isRatelimitSet := rl.Local.RequestsPerSecond > 0

	// Top-level RequestsPerSecond can be 0 (unset) or a positive number.
	if rl.Local.RequestsPerSecond < 0 {
		merr = multierror.Append(merr,
			fmt.Errorf("RequestsPerSecond must be positive, got %d", rl.Local.RequestsPerSecond))
	}

	if rl.Local.RequestsPerSecond == 0 && rl.Local.RequestsMaxBurst > 0 {
		merr = multierror.Append(merr,
			fmt.Errorf("RequestsPerSecond must be greater than 0 if RequestsMaxBurst is set"))
	}

	if rl.Local.RequestsMaxBurst < 0 {
		merr = multierror.Append(merr,
			fmt.Errorf("RequestsMaxBurst must be positive, got %d", rl.Local.RequestsMaxBurst))
	}

	// If RequestsMaxBurst is unset, default to RequestsPerSecond
	if rl.Local.RequestsMaxBurst == 0 && rl.Local.RequestsPerSecond > 0 {
		rl.Local.RequestsMaxBurst = rl.Local.RequestsPerSecond
	}

	if rl.Local.RequestsPercentEnabled < 0 || rl.Local.RequestsPercentEnabled > 100 {
		merr = multierror.Append(merr,
			fmt.Errorf("RequestsPercentEnabled must be between 0 and 100, got %v", rl.Local.RequestsPercentEnabled))
	}

	if rl.Local.RequestsPercentEnforced < 0 || rl.Local.RequestsPercentEnforced > 100 {
		merr = multierror.Append(merr,
			fmt.Errorf("RequestsPercentEnforced must be between 0 and 100, got %v", rl.Local.RequestsPercentEnforced))
	}

	for i, route := range rl.Local.Routes {
		if exact, prefix, regex := route.PathExact != "", route.PathPrefix != "", route.PathRegex != ""; (!exact && !prefix && !regex) ||
			(exact && prefix) || (exact && regex) || (prefix && regex) {
			merr = multierror.Append(merr,
				fmt.Errorf("Routes[%d] must define exactly one of PathExact, PathPrefix, or PathRegex", i))
		}

		// Set to true if there are any valid route-level rate limits.
		isRatelimitSet = isRatelimitSet || route.RequestsPerSecond > 0

		// Unlike top-level RequestsPerSecond, any route MUST have a RequestsPerSecond defined.
		if route.RequestsPerSecond <= 0 {
			merr = multierror.Append(merr,
				fmt.Errorf("Routes[%d].RequestsPerSecond must be greater than 0, got %d", i, route.RequestsPerSecond))
		}

		if route.RequestsMaxBurst < 0 {
			merr = multierror.Append(merr,
				fmt.Errorf("Routes[%d].RequestsMaxBurst must be positive, got %d", i, route.RequestsPerSecond))
		}

		// If RequestsMaxBurst is unset, default to RequestsPerSecond
		if route.RequestsMaxBurst == 0 {
			rl.Local.Routes[i].RequestsMaxBurst = route.RequestsPerSecond
		}

		if route.RequestsPercentEnabled < 0 || route.RequestsPercentEnabled > 100 {
			merr = multierror.Append(merr,
				fmt.Errorf("Routes[%d].RequestsPercentEnabled must be between 0 and 100, got %v", i, route.RequestsPercentEnabled))
		}

		if route.RequestsPercentEnforced < 0 || route.RequestsPercentEnforced > 100 {
			merr = multierror.Append(merr,
				fmt.Errorf("Routes[%d].RequestsPercentEnforced must be between 0 and 100, got %v", i, route.RequestsPercentEnforced))
		}
	}

	if !isRatelimitSet {
		merr = multierror.Append(merr, errors.New("At least one of top-level or route-level RequestsPerSecond must be set."))
	}

	return merr
}

// CanApply determines if the extension can apply to the given extension configuration.
func (rl *ratelimit) CanApply(config *extensioncommon.RuntimeConfig) bool {
	return config.Kind == api.ServiceKindConnectProxy
}

func (rl *ratelimit) PatchFilters(cfg *extensioncommon.RuntimeConfig, ff []*envoy_listener_v3.Filter, isInboundListener bool) ([]*envoy_listener_v3.Filter, error) {
	if !isInboundListener {
		return ff, nil
	}
	// only http supported at this time
	switch cfg.Protocol {
	case "http", "http2", "grpc":
	default:
		return ff, fmt.Errorf("unsupported protocol %q; expected http, http2, or grpc", cfg.Protocol)
	}

	ff, err := rl.insertTopLevelFilter(ff)
	if err != nil {
		return ff, fmt.Errorf("failed to insert top level local_ratelimit filter: %w", err)
	}

	if len(rl.Local.Routes) > 0 {
		hcm, i, err := extensioncommon.GetHTTPConnectionManager(ff...)
		if err != nil {
			return ff, fmt.Errorf("failed to get http_connection_manager: %w", err)
		}

		publicListener := getPublicListener(hcm)
		if publicListener == nil {
			return ff, errors.New("no public_listener found")
		}

		if err := rl.upsertRouteFilters(publicListener); err != nil {
			return ff, fmt.Errorf("failed to apply local_ratelimit filters to public_listener routes: %w", err)
		}

		// Mutating hcm does not affect the serialized data in ff so we replace it entirely
		newHcm, err := extensioncommon.MakeFilter("envoy.filters.network.http_connection_manager", hcm)
		if err != nil {
			return ff, fmt.Errorf("failed to create new http_connection_manager filter: %w", err)
		}
		ff[i] = newHcm
	}

	return ff, nil
}

// insertTopLevelFilter inserts a local_ratelimit http filter applying to
// all routes for a service into ff.
func (rl *ratelimit) insertTopLevelFilter(ff []*envoy_listener_v3.Filter) ([]*envoy_listener_v3.Filter, error) {
	topLevelFilter := &envoy_ratelimit.LocalRateLimit{
		StatPrefix: xdscommon.PublicListenerName,
	}

	if rl.Local.RequestsPerSecond > 0 {
		topLevelFilter.TokenBucket = &envoy_type_v3.TokenBucket{
			FillInterval:  durationpb.New(time.Second),
			TokensPerFill: wrapperspb.UInt32(uint32(rl.Local.RequestsPerSecond)),
			MaxTokens:     uint32(rl.Local.RequestsMaxBurst), // validate() ensures this is not 0
		}
		topLevelFilter.FilterEnabled = &envoy_core_v3.RuntimeFractionalPercent{
			DefaultValue: &envoy_type_v3.FractionalPercent{
				Numerator:   uint32(rl.Local.RequestsPercentEnabled),
				Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
			},
		}
		topLevelFilter.FilterEnforced = &envoy_core_v3.RuntimeFractionalPercent{
			DefaultValue: &envoy_type_v3.FractionalPercent{
				Numerator:   uint32(rl.Local.RequestsPercentEnforced),
				Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
			},
		}
	}

	// Note that even if top level filter is unconfigured, we still inject
	// an empty filter according to envoy documentation:
	// https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/local_rate_limit_filter#example-configuration
	ratelimitHttpFilter, err := extensioncommon.MakeEnvoyHTTPFilter(
		"envoy.filters.http.local_ratelimit",
		topLevelFilter,
	)
	if err != nil {
		return ff, fmt.Errorf("failed to make local_ratelimit filter: %w", err)
	}

	return extensioncommon.InsertHTTPFilter(
		ff,
		ratelimitHttpFilter,
		extensioncommon.InsertOptions{
			Location:   extensioncommon.InsertAfterFirstMatch,
			FilterName: "envoy.filters.http.rbac",
		},
	)
}

const (
	pathTypeUnknown = iota
	pathTypeExact
	pathTypePrefix
	pathTypeRegex
)

// routeKey is used to match Envoy and Consul's
// PathExact/PathPrefix/PathRegex representations.
type routeKey struct {
	pathType int
	key      string
}

func (rk routeKey) String() string {
	switch rk.pathType {
	case pathTypeExact:
		return "PathExact: " + rk.key
	case pathTypePrefix:
		return "PathPrefix: " + rk.key
	case pathTypeRegex:
		return "PathRegex: " + rk.key
	default:
		return "UNKNOWN: " + rk.key
	}
}

// upsertRouteFilters applies route-level rate limits to the virtual host.
// If any matching routes already exists^, the local_ratelimit filter is
// added to that route. If no matching routes exist, a new route is added
// to the virtual host.
//
// ^The only features affecting the public_listener's routes at this time
// are service router's RequestTimeout and IdleTimeout which are applied
// to prefix "/".
func (rl *ratelimit) upsertRouteFilters(vh *envoy_route_v3.VirtualHost) error {
	// Load all indices of existing routes of the virtual host in a lookup table
	routeMap := make(map[routeKey]int)
	for i, route := range vh.GetRoutes() {
		key := keyFromRouteMatch(route.GetMatch())
		// Envoy routes can match on non-path fields like Headers, Methods, and QueryParams.
		// If they do not overlap with ratelimit paths, we can safely ignore them.
		if key.pathType == pathTypeUnknown {
			continue
		}
		routeMap[key] = i
	}

	var newRoutes []*envoy_route_v3.Route
	// Walk through the extension's configured routes
	for _, route := range rl.Local.Routes {
		key := keyFromRouteConfig(route)

		routeBucket := envoy_type_v3.TokenBucket{
			FillInterval: durationpb.New(time.Second),
			// validate() ensures TokensPerFill and MaxTokens are valid
			TokensPerFill: wrapperspb.UInt32(uint32(route.RequestsPerSecond)),
			MaxTokens:     uint32(route.RequestsMaxBurst),
		}

		filter, err := anypb.New(
			&envoy_ratelimit.LocalRateLimit{
				TokenBucket: &routeBucket,
				// Note that we do not use route-specific stat prefixes.
				// Routes may have high cardinality which might impact
				// envoy stat collection.
				StatPrefix: xdscommon.PublicListenerName,
				FilterEnabled: &envoy_core_v3.RuntimeFractionalPercent{
					DefaultValue: &envoy_type_v3.FractionalPercent{
						Numerator:   uint32(route.RequestsPercentEnabled),
						Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
					},
				},
				FilterEnforced: &envoy_core_v3.RuntimeFractionalPercent{
					DefaultValue: &envoy_type_v3.FractionalPercent{
						Numerator:   uint32(route.RequestsPercentEnforced),
						Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
					},
				},
			},
		)
		if err != nil {
			return fmt.Errorf("failed to make filter for route %s: %w", key, err)
		}

		// Existing route exists, so add to its Typed Config map
		if idx, ok := routeMap[key]; ok {
			typConf := vh.Routes[idx].GetTypedPerFilterConfig()
			if typConf == nil {
				typConf = make(map[string]*anypb.Any)
			}
			typConf["envoy.filters.http.local_ratelimit"] = filter
			vh.Routes[idx].TypedPerFilterConfig = typConf
			continue
		}

		// If route does not exist, we need to create one
		newRoute := &envoy_route_v3.Route{
			Match: routeMatchFromkey(key),
			Action: &envoy_route_v3.Route_Route{
				Route: &envoy_route_v3.RouteAction{
					ClusterSpecifier: &envoy_route_v3.RouteAction_Cluster{
						Cluster: xdscommon.LocalAppClusterName,
					},
				},
			},
			TypedPerFilterConfig: map[string]*anypb.Any{
				"envoy.filters.http.local_ratelimit": filter,
			},
		}
		newRoutes = append(newRoutes, newRoute)
	}

	// Ordering of routes is important because Envoy picks the first
	// match. By default, the public_listener will have a catch-all
	// prefix "/" route. We want to place any newly defined routes from
	// ratelimit config between any pre-existing routes from the virtual
	// host and the catch-all route:
	//
	// 1. Existing routes (merged with any overlapping ratelimit routes)
	// 2. New Ratelimit routes
	// 3. "/" prefix route
	numExistingRoutes := len(vh.Routes)

	vh.Routes = append(
		vh.Routes[:numExistingRoutes-1],
		append(newRoutes, vh.Routes[numExistingRoutes-1])...,
	)
	return nil
}

func getPublicListener(hcm *envoy_http_v3.HttpConnectionManager) *envoy_route_v3.VirtualHost {
	for _, host := range hcm.GetRouteConfig().GetVirtualHosts() {
		if host.Name == xdscommon.PublicListenerName {
			return host
		}
	}
	return nil
}

func keyFromRouteMatch(match *envoy_route_v3.RouteMatch) routeKey {
	if path := match.GetPath(); path != "" {
		return routeKey{pathTypeExact, path}
	}
	if prefix := match.GetPrefix(); prefix != "" {
		return routeKey{pathTypePrefix, prefix}
	}
	if regex := match.GetSafeRegex().GetRegex(); regex != "" {
		return routeKey{pathTypeRegex, regex}
	}
	return routeKey{}
}

func routeMatchFromkey(key routeKey) *envoy_route_v3.RouteMatch {
	switch key.pathType {
	case pathTypeExact:
		return &envoy_route_v3.RouteMatch{
			PathSpecifier: &envoy_route_v3.RouteMatch_Path{
				Path: key.key,
			},
		}
	case pathTypePrefix:
		return &envoy_route_v3.RouteMatch{
			PathSpecifier: &envoy_route_v3.RouteMatch_Prefix{
				Prefix: key.key,
			},
		}
	case pathTypeRegex:
		return &envoy_route_v3.RouteMatch{
			PathSpecifier: &envoy_route_v3.RouteMatch_SafeRegex{
				SafeRegex: &envoy_matcher_v3.RegexMatcher{
					Regex: key.key,
				},
			},
		}
	default:
		// At this point it is programmer error, as validate()
		// should ensure one of the above is set.
		return nil
	}
}

func keyFromRouteConfig(rc LocalRouteConfig) routeKey {
	if rc.PathExact != "" {
		return routeKey{pathTypeExact, rc.PathExact}
	}
	if rc.PathPrefix != "" {
		return routeKey{pathTypePrefix, rc.PathPrefix}
	}
	if rc.PathRegex != "" {
		return routeKey{pathTypeRegex, rc.PathRegex}
	}
	// At this point it is programmer error, as validate()
	// should ensure one of the above is set.
	return routeKey{}
}
