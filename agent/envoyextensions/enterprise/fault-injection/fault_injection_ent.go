package faultinjection

import (
	"fmt"
	"time"

	envoy_listener_v3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	envoy_route_v3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_fault_common_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/common/fault/v3"
	envoy_fault_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/fault/v3"
	envoy_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	envoy_type_v3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/mitchellh/mapstructure"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/envoyextensions/extensioncommon"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
)

const Name = "builtin/fault-injection"
const EnvoyName = "envoy.extensions.filters.http.fault.v3.HTTPFault"

var _ extensioncommon.BasicExtension = (*filter)(nil)

type filter struct {
	extensioncommon.BasicExtensionAdapter
	Config Config
}

// Constructor follows a specific function signature required for the extension registration.
func Constructor(ext api.EnvoyExtension) (extensioncommon.EnvoyExtender, error) {
	var f filter
	if name := ext.Name; name != Name {
		return nil, fmt.Errorf("expected extension name \"%s\" but got %q", Name, name)
	}
	if err := f.fromArguments(ext.Arguments); err != nil {
		return nil, err
	}
	return &extensioncommon.BasicEnvoyExtender{
		Extension: &f,
	}, nil
}

func (f *filter) fromArguments(args map[string]interface{}) error {
	if err := mapstructure.Decode(args, f); err != nil {
		return fmt.Errorf("error decoding extension arguments: %v", err)
	}
	return f.Config.validate()
}

// CanApply determines if the extension can apply to the given extension configuration.
func (f *filter) CanApply(config *extensioncommon.RuntimeConfig) bool {
	return config.Kind == api.ServiceKindConnectProxy
}

func (f *filter) PatchFilters(cfg *extensioncommon.RuntimeConfig, ff []*envoy_listener_v3.Filter, isInboundListener bool) ([]*envoy_listener_v3.Filter, error) {
	// Apply the filter at the upstream. We want the InboundListener on the upstream service.
	if !isInboundListener {
		return ff, nil
	}

	// Note that this filter must come before all other filters including the router filter.
	// https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/fault_filter#configuration
	var delay *envoy_fault_common_v3.FaultDelay
	if f.Config.Delay.Percentage > 0 {
		delay = &envoy_fault_common_v3.FaultDelay{
			FaultDelaySecifier: &envoy_fault_common_v3.FaultDelay_FixedDelay{
				FixedDelay: durationpb.New(time.Duration(f.Config.Delay.Duration) * time.Millisecond),
			},
			Percentage: &envoy_type_v3.FractionalPercent{
				Numerator:   uint32(f.Config.Delay.Percentage),
				Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
			},
		}
	}

	var abort *envoy_fault_http_v3.FaultAbort
	if f.Config.Abort.Percentage > 0 {
		abort = &envoy_fault_http_v3.FaultAbort{
			Percentage: &envoy_type_v3.FractionalPercent{
				Numerator:   uint32(f.Config.Abort.Percentage),
				Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
			},
		}

		if f.Config.Abort.HTTPStatus > 0 {
			abort.ErrorType = &envoy_fault_http_v3.FaultAbort_HttpStatus{
				HttpStatus: f.Config.Abort.HTTPStatus,
			}
		} else {
			// this has to be set based on our validate if the AbortHTTPStatus is not
			abort.ErrorType = &envoy_fault_http_v3.FaultAbort_GrpcStatus{
				GrpcStatus: f.Config.Abort.GRPCStatus,
			}
		}
	}

	var limit *envoy_fault_common_v3.FaultRateLimit
	if f.Config.Bandwidth.Percentage > 0 {
		limit = &envoy_fault_common_v3.FaultRateLimit{
			LimitType: &envoy_fault_common_v3.FaultRateLimit_FixedLimit_{
				FixedLimit: &envoy_fault_common_v3.FaultRateLimit_FixedLimit{
					LimitKbps: uint64(f.Config.Bandwidth.Limit),
				},
			},
			Percentage: &envoy_type_v3.FractionalPercent{
				Numerator:   uint32(f.Config.Bandwidth.Percentage),
				Denominator: envoy_type_v3.FractionalPercent_HUNDRED,
			},
		}
	}

	hcm, i, err := extensioncommon.GetHTTPConnectionManager(ff...)
	if err != nil {
		return ff, fmt.Errorf("failed to get http_connection_manager: %w", err)
	}

	// Update to add user agent and use remote address
	hcm.AddUserAgent = wrapperspb.Bool(true)
	hcm.UseRemoteAddress = wrapperspb.Bool(true)

	// Mutating hcm does not affect the serialized data in ff so we replace it entirely
	newHcm, err := extensioncommon.MakeFilter("envoy.filters.network.http_connection_manager", hcm)
	if err != nil {
		return ff, fmt.Errorf("failed to create new http_connection_manager filter: %w", err)
	}
	ff[i] = newHcm

	fiFilter, err := extensioncommon.MakeEnvoyHTTPFilter(
		EnvoyName,
		&envoy_fault_http_v3.HTTPFault{
			Delay:             delay,
			Abort:             abort,
			ResponseRateLimit: limit,
			UpstreamCluster:   "local_app",
			Headers:           f.Config.Headers.toEnvoy(),
			DownstreamNodes:   f.Config.DownstreamServices.WithProxySuffix(),
		})
	if err != nil {
		return ff, fmt.Errorf("failed to make fault injection filter: %w", err)
	}

	return extensioncommon.InsertHTTPFilter(
		ff,
		fiFilter,
		extensioncommon.InsertOptions{
			Location: extensioncommon.InsertFirst,
		})
}

// TODO(john.landa) remove duplicate with rate limit filter
func getPublicListener(hcm *envoy_http_v3.HttpConnectionManager) *envoy_route_v3.VirtualHost {
	for _, host := range hcm.GetRouteConfig().GetVirtualHosts() {
		if host.Name == xdscommon.PublicListenerName {
			return host
		}
	}
	return nil
}
