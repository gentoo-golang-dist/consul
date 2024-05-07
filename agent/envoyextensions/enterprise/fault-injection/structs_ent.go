package faultinjection

import (
	"fmt"

	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_matcher_v3 "github.com/envoyproxy/go-control-plane/envoy/type/matcher/v3"
	"github.com/hashicorp/go-multierror"
)

// Config exposes a set of the runtime settings for the envoy fault injection filter.
// See envoy docs for more information: https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/fault_filter#runtime
type Config struct {
	// Headers is the set of Header configurations to match requests on.
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/config/route/v3/route_components.proto#config-route-v3-headermatcher
	Headers Headers

	// TODO(john.landa) We may want to make a more complex bit of config here. If we split this into DownstreamNodes and
	// DownstreamServices, we can handle strings differently.
	//
	// DownstreamServices is the set of downstream services to which the filter should apply.
	// If not configured, the filter will apply to all downstream services of the UpstreamService.
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/fault/v3/fault.proto#extensions-filters-http-fault-v3-httpfault
	DownstreamServices DownstreamServices

	// Abort is the configuration for the Abort behavior of the fault injection filter.
	Abort Abort

	// Delay is the configuration for the Delay behavior of the fault injection filter.
	Delay Delay

	// Bandwidth is the configuration for the Bandwidth behavior of the fault injection filter.
	Bandwidth Bandwidth
}

type DownstreamServices []string

func (d DownstreamServices) WithProxySuffix() []string {
	out := make([]string, 0, len(d))
	for _, downstream := range d {
		// TODO(john.landa) this may not always be "-sidecar-proxy" if people are registering their own proxy
		out = append(out, fmt.Sprintf("%s-sidecar-proxy", downstream))
	}

	return out
}

func (c *Config) validate() error {
	var merr error

	// at least one of Fault, Delay, or Bandwidth have been configured with a percentage above 0
	if c.Abort.Percentage <= 0 && c.Delay.Percentage <= 0 && c.Bandwidth.Percentage <= 0 {
		merr = multierror.Append(merr,
			fmt.Errorf("at least one of AbortPercentage, DelayPercentage, or BandwidthPercentage must be greater than 0"))
	}

	if c.Abort.Percentage > 100 {
		merr = multierror.Append(merr,
			fmt.Errorf("AbortPercentage must be in the range of 0 to 100, inclusive"))
	}

	if c.Delay.Percentage > 100 {
		merr = multierror.Append(merr,
			fmt.Errorf("DelayPercentage must be in the range of 0 to 100, inclusive"))
	}

	if c.Bandwidth.Percentage > 100 {
		merr = multierror.Append(merr,
			fmt.Errorf("BandwidthPercentage must be in the range of 0 to 100, inclusive"))
	}

	if c.Abort.Percentage > 0 &&
		((c.Abort.HTTPStatus == 0 && c.Abort.GRPCStatus == 0) || (c.Abort.HTTPStatus > 0 && c.Abort.GRPCStatus > 0)) {
		merr = multierror.Append(merr,
			fmt.Errorf("when AbortPercentage is greater than 0, exactly one of AbortHTTPStatus and AbortGRPCStatus must be set to a value greater than 0"))
	}

	if c.Delay.Percentage > 0 && c.Delay.Duration == 0 {
		merr = multierror.Append(merr,
			fmt.Errorf("when DelayPercentage is greater than 0, DelayDuration must be set to a value greater than 0"))
	}

	if c.Bandwidth.Percentage > 0 && c.Bandwidth.Limit == 0 {
		merr = multierror.Append(merr,
			fmt.Errorf("when BandwidthPercentage is greater than 0, BandwidthLimit must be set to a value greater than 0"))
	}

	err := c.Headers.validate()
	if err != nil {
		merr = multierror.Append(merr, err)
	}

	return merr
}

// Abort contains the configuration for the Abort request behavior of the fault injection filter.
type Abort struct {
	// HTTPStatus is the code to use when aborting an HTTP request
	// Precisely one of HTTPStatus and GRPCStatus must be set.
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/fault/v3/fault.proto#extensions-filters-http-fault-v3-faultabort
	HTTPStatus uint32

	// GRPCStatus is the code to use when aborting a GRPC request.
	// Precisely one of HTTPStatus and GRPCStatus must be set.
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/fault/v3/fault.proto#extensions-filters-http-fault-v3-faultabort
	GRPCStatus uint32

	// Percentage is the percentage of requests/operations/connections that will be aborted with the
	// error code provided by HTTPStatus or GRPCStatus.
	// The value must be in the range [0, 100].
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/http/fault/v3/fault.proto#extensions-filters-http-fault-v3-faultabort
	Percentage uint8
}

// Delay contains the configuration settings for the Delay behavior of the fault injection filter.
type Delay struct {
	// Duration is the duration of the fixed delay before forwarding the operation upstream in milliseconds.
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/common/fault/v3/fault.proto#extensions-filters-common-fault-v3-faultdelay
	Duration uint

	// Percentage is the percentage of requests/operations/connections that will have the delay injected.
	// The value must be in the range [0, 100].
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/common/fault/v3/fault.proto#extensions-filters-common-fault-v3-faultdelay
	Percentage uint8
}

// Bandwidth contains the configuration settings for the Bandwidth limit behavior of the fault injection filter.
type Bandwidth struct {
	// Limit is the value of the limit of data allowed through the filter. The value is in KiB/s.
	// When the limit is exceeded, requests/operations/connections will be subject to rate limiting.
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/common/fault/v3/fault.proto#extensions-filters-common-fault-v3-faultratelimit-fixedlimit
	Limit uint

	// Percentage is the requests/operations/connections that will have the rate limiting injected.
	// The value must be in the range [0, 100].
	// https://www.envoyproxy.io/docs/envoy/latest/api-v3/extensions/filters/common/fault/v3/fault.proto#extensions-filters-common-fault-v3-faultratelimit-fixedlimit
	Percentage uint8
}

// Header is a header to match on when deciding whether to apply the fault injection envoy filter or not.
// This is probably a dup of some other struct since we support it elsewhere.
// @TODO use common one or refactor so there is a common one
// https://www.envoyproxy.io/docs/envoy/latest/api-v3/config/route/v3/route_components.proto#config-route-v3-headermatcher
type Header struct {

	// Name specifies the name of the header to match on.
	Name string

	// Present enables a match if the header configured in the Name field is present in the request.
	// Exactly one of Present, Exact, Prefix, Suffix, or Regex must be specified.
	Present bool

	// Exact specifies a value for the header key set in the Name field. The filter will apply if the value
	// in the request of the header key Name matches Exact.
	// Exactly one of Present, Exact, Prefix, Suffix, or Regex must be specified.
	Exact string

	// Prefix species a prefix value to match on for the value of the key set in the Name field.
	// The filter will apply if the value in the request of the header key Name begins with Prefix.
	// Exactly one of Present, Exact, Prefix, Suffix, or Regex must be specified.
	Prefix string

	// Suffix specifies a suffix value to match on for the value of the key set in the Name field.
	// The filter will apply if the value in the request of the header key Name ends with Suffix.
	// Exactly one of Present, Exact, Prefix, Suffix, or Regex must be specified.
	Suffix string

	// Regex specifies a regular expression to use to try and match on the value of the header with key Name.
	// The filter will apply if the value in the request of the header key Name matches the regular expression Regex.
	// Exactly one of Present, Exact, Prefix, Suffix, or Regex must be specified.
	Regex string

	// Invert inverts the matching logic configured in the header. The default value is false.
	Invert bool
}

func (h *Header) validate() error {
	var merr error
	if h.Name == "" {
		merr = multierror.Append(merr,
			fmt.Errorf("header Name may not be empty"))
	}

	if countTrue(h.Present, h.Exact != "", h.Prefix != "", h.Suffix != "", h.Regex != "") != 1 {
		merr = multierror.Append(merr,
			fmt.Errorf("header %s must have exactly one matching specifier: exactly one of Present, Exact, Prefix, Suffix, or Regex must be set", h.Name))
	}

	return merr
}

type Headers []Header

func (hs Headers) validate() error {
	var merr error
	for _, h := range hs {
		if err := h.validate(); err != nil {
			merr = multierror.Append(merr, err)
		}
	}

	return merr
}

// TODO: this is very similar to what is used in agent/xds/rbac.go
// We may wish to consolidate these.
func (h Headers) toEnvoy() []*envoy_route_v3.HeaderMatcher {
	if len(h) <= 0 {
		return nil
	}

	// preallocate since we know the size already
	headers := make([]*envoy_route_v3.HeaderMatcher, 0, len(h))
	for _, header := range h {
		switch {
		case header.Present:
			headers = append(headers, &envoy_route_v3.HeaderMatcher{
				Name: header.Name,
				HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_PresentMatch{
					PresentMatch: true,
				},
				InvertMatch: header.Invert,
			})
		case header.Exact != "":
			headers = append(headers, &envoy_route_v3.HeaderMatcher{
				Name: header.Name,
				HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_StringMatch{
					StringMatch: &envoy_matcher_v3.StringMatcher{
						MatchPattern: &envoy_matcher_v3.StringMatcher_Exact{
							Exact: header.Exact,
						},
						IgnoreCase: false,
					},
				},
				InvertMatch: header.Invert,
			})
		case header.Prefix != "":
			headers = append(headers, &envoy_route_v3.HeaderMatcher{
				Name: header.Name,
				HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_StringMatch{
					StringMatch: &envoy_matcher_v3.StringMatcher{
						MatchPattern: &envoy_matcher_v3.StringMatcher_Prefix{
							Prefix: header.Prefix,
						},
						IgnoreCase: false,
					},
				},
				InvertMatch: header.Invert,
			})
		case header.Suffix != "":
			headers = append(headers, &envoy_route_v3.HeaderMatcher{
				Name: header.Name,
				HeaderMatchSpecifier: &envoy_route_v3.HeaderMatcher_StringMatch{
					StringMatch: &envoy_matcher_v3.StringMatcher{
						MatchPattern: &envoy_matcher_v3.StringMatcher_Suffix{
							Suffix: header.Suffix,
						},
						IgnoreCase: false,
					},
				},
				InvertMatch: header.Invert,
			})
		case header.Regex != "":
			headers = append(headers, &envoy_route_v3.HeaderMatcher{
				Name: header.Name,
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
								Regex: header.Regex,
							},
						},
						IgnoreCase: false,
					},
				},
				InvertMatch: header.Invert,
			})
		default:
			// this should be impossible since we validated the headers
			// along with the config earlier
			continue
		}
	}

	return headers
}

// TODO: this is used in multiple places and could be moved to a utility package
func countTrue(vals ...bool) int {
	var result int
	for _, v := range vals {
		if v {
			result++
		}
	}
	return result
}
