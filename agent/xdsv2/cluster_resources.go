package xdsv2

import (
	"fmt"

	envoy_cluster_v3 "github.com/envoyproxy/go-control-plane/envoy/config/cluster/v3"
	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	envoy_endpoint_v3 "github.com/envoyproxy/go-control-plane/envoy/config/endpoint/v3"
	envoy_aggregate_cluster_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/clusters/aggregate/v3"
	envoy_type_v3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/hashicorp/consul/proto-public/pbmesh/v1alpha1/pbproxystate"
<<<<<<< HEAD
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

func (pr *ProxyResources) makeXDSClusters() ([]proto.Message, error) {
	clusters := make([]proto.Message, 0)

	for clusterName := range pr.proxyState.Clusters {
		protoCluster, err := pr.makeClusters(clusterName)
		// TODO: aggregate errors for clusters and still return any properly formed clusters.
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, protoCluster...)
	}

	return clusters, nil
=======
	"google.golang.org/protobuf/types/known/anypb"
)

func (pr *ProxyResources) makeXDSClusters() error {
	for clusterName, _ := range pr.proxyState.Clusters {
		err := pr.makeCluster(clusterName)
		// TODO: aggregate errors for clusters and still return any properly formed clusters.
		if err != nil {
			return err
		}
	}

	return nil
}

// TODO(proxystate): In a future PR this will create clusters and add it to ProxyResources.proxyState
func (pr *ProxyResources) makeEnvoyClusterFromL4Destination(name string) error {
	return nil
>>>>>>> a5118be480 (cleanup duplicate cluster values)
}

func (pr *ProxyResources) makeClusters(name string) ([]proto.Message, error) {
	clusters := make([]proto.Message, 0)
	proxyStateCluster, ok := pr.proxyState.Clusters[name]
	if !ok {
		return nil, fmt.Errorf("cluster %q not found", name)
	}
	switch proxyStateCluster.Group.(type) {
	case *pbproxystate.Cluster_FailoverGroup:
		fg := proxyStateCluster.GetFailoverGroup()
		clusters, err := pr.makeEnvoyAggregateCluster(name, proxyStateCluster.Protocol, fg)
		if err != nil {
			return nil, err
		}
		for _, c := range clusters {
			clusters = append(clusters, c)
		}
<<<<<<< HEAD

	case *pbproxystate.Cluster_EndpointGroup:
		eg := proxyStateCluster.GetEndpointGroup()
		cluster, err := pr.makeEnvoyCluster(name, proxyStateCluster.Protocol, eg)
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, cluster)
	}
	return clusters, nil
=======
	case *pbproxystate.Cluster_EndpointGroup:
		eg := proxyStateCluster.Group.(*pbproxystate.Cluster_EndpointGroup)
		cluster, err := pr.makeEnvoyCluster(name, eg.EndpointGroup)
		if err != nil {
			return err
		}
		pr.envoyResources[xdscommon.ClusterType] = append(pr.envoyResources[xdscommon.ClusterType], cluster)
	}

	return nil
>>>>>>> a5118be480 (cleanup duplicate cluster values)
}

func getEnvoyClusterType(cluster *pbproxystate.Cluster) *envoy_cluster_v3.Cluster_Type {
	if cluster.GetEndpointGroup().GetDynamic() != nil {
		return &envoy_cluster_v3.Cluster_Type{Type: envoy_cluster_v3.Cluster_EDS}
	} else if cluster.GetEndpointGroup().GetPassthrough() != nil {
		return &envoy_cluster_v3.Cluster_Type{Type: envoy_cluster_v3.Cluster_ORIGINAL_DST}
	}
	return &envoy_cluster_v3.Cluster_Type{Type: envoy_cluster_v3.Cluster_STATIC}
}

func getEnvoyOutlierDetection(outlierDetection *pbproxystate.OutlierDetection) *envoy_cluster_v3.OutlierDetection {
	if outlierDetection == nil {
		return &envoy_cluster_v3.OutlierDetection{}
	}
	return &envoy_cluster_v3.OutlierDetection{
		BaseEjectionTime:         outlierDetection.GetBaseEjectionTime(),
		Consecutive_5Xx:          outlierDetection.GetConsecutive_5Xx(),
		EnforcingConsecutive_5Xx: outlierDetection.GetEnforcingConsecutive_5Xx(),
		Interval:                 outlierDetection.GetInterval(),
		MaxEjectionPercent:       outlierDetection.GetMaxEjectionPercent(),
	}
}

func getEnvoyCircuitBreakers(circuitBreakers *pbproxystate.CircuitBreakers) *envoy_cluster_v3.CircuitBreakers {
	if circuitBreakers == nil {
		return nil
	}
	if circuitBreakers.GetUpstreamLimits() == nil {
		return &envoy_cluster_v3.CircuitBreakers{}
	}
	return &envoy_cluster_v3.CircuitBreakers{
		Thresholds: []*envoy_cluster_v3.CircuitBreakers_Thresholds{
			&envoy_cluster_v3.CircuitBreakers_Thresholds{
				MaxConnections:     circuitBreakers.GetUpstreamLimits().GetMaxConnections(),
				MaxPendingRequests: circuitBreakers.GetUpstreamLimits().GetMaxPendingRequests(),
				MaxRequests:        circuitBreakers.GetUpstreamLimits().GetMaxConcurrentRequests(),
			},
		},
	}
}
func getHttpProtocolOptions(protocol string) (map[string]*anypb.Any, error) {
	if !(protocol == "http2" || protocol == "grpc") {
		// do not error.  returning nil means it won't get set.
		return nil, nil
	}
	cfg := &envoy_upstreams_v3.HttpProtocolOptions{
		UpstreamProtocolOptions: &envoy_upstreams_v3.HttpProtocolOptions_ExplicitHttpConfig_{
			ExplicitHttpConfig: &envoy_upstreams_v3.HttpProtocolOptions_ExplicitHttpConfig{
				ProtocolConfig: &envoy_upstreams_v3.HttpProtocolOptions_ExplicitHttpConfig_Http2ProtocolOptions{
					Http2ProtocolOptions: &envoy_core_v3.Http2ProtocolOptions{},
				},
			},
		},
	}
	any, err := anypb.New(cfg)
	if err != nil {
		return nil, err
	}
	return map[string]*anypb.Any{
		"envoy.extensions.upstreams.http.v3.HttpProtocolOptions": any,
	}, nil
}

// makeClusterFromUserConfig returns the listener config decoded from an
// arbitrary proto3 json format string or an error if it's invalid.
//
// For now we only support embedding in JSON strings because of the hcl parsing
// pain (see Background section in the comment for decode.HookWeakDecodeFromSlice).
// This may be fixed in decode.HookWeakDecodeFromSlice in the future.
//
// When we do that we can support just nesting the config directly into the
// JSON/hcl naturally but this is a stop-gap that gets us an escape hatch
// immediately. It's also probably not a bad thing to support long-term since
// any config generated by other systems will likely be in canonical protobuf
// from rather than our slight variant in JSON/hcl.
func makeClusterFromJson(configJSON string) (*envoy_cluster_v3.Cluster, error) {
	// Type field is present so decode it as a types.Any
	var any anypb.Any
	err := protojson.Unmarshal([]byte(configJSON), &any)
	if err != nil {
		return nil, err
	}

	// And then unmarshal the listener again...
	var c envoy_cluster_v3.Cluster
	err = proto.Unmarshal(any.Value, &c)
	if err != nil {
		return nil, err
	}
	return &c, err
}

func (pr *ProxyResources) makeEnvoyCluster(cluster *pbproxystate.Cluster, endpoints []*pbproxystate.Endpoint) (*envoy_cluster_v3.Cluster, error) {
	if len(cluster.EscapeHatchClusterJson) > 0 {
		return makeClusterFromJson(cluster.EscapeHatchClusterJson)
	}

	clusterDiscoveryType := getEnvoyClusterType(cluster)
	protocolOptions, err := getHttpProtocolOptions(cluster.Protocol)
	if err != nil {
		return nil, err
	}
	envoyCluster := &envoy_cluster_v3.Cluster{
		Name:                          cluster.GetName(),
		ClusterDiscoveryType:          clusterDiscoveryType,
		AltStatName:                   cluster.GetAltStatName(),
		TypedExtensionProtocolOptions: protocolOptions,
	}
	if clusterDiscoveryType.Type == envoy_cluster_v3.Cluster_STATIC {
		staticConfig := cluster.GetEndpointGroup().GetStatic().GetConfig()
		envoyCluster.LoadAssignment = makeEnvoyClusterLoadAssignment(cluster.GetName(), endpoints)
		envoyCluster.ConnectTimeout = staticConfig.GetConnectTimeout()
		envoyCluster.CircuitBreakers = getEnvoyCircuitBreakers(staticConfig.GetCircuitBreakers())
	} else if clusterDiscoveryType.Type == envoy_cluster_v3.Cluster_EDS {
		dynamic := cluster.GetEndpointGroup().GetDynamic()
		dynamicConfig := dynamic.GetConfig()
		envoyCluster.ConnectTimeout = cluster.GetEndpointGroup().GetDynamic().GetConfig().GetConnectTimeout()
		envoyCluster.EdsClusterConfig = &envoy_cluster_v3.Cluster_EdsClusterConfig{
			EdsConfig: &envoy_core_v3.ConfigSource{
				ResourceApiVersion: envoy_core_v3.ApiVersion_V3,
				ConfigSourceSpecifier: &envoy_core_v3.ConfigSource_Ads{
					Ads: &envoy_core_v3.AggregatedConfigSource{},
				},
			},
		}
		if !dynamicConfig.DisablePanicThreshold {
			envoyCluster.CommonLbConfig = &envoy_cluster_v3.Cluster_CommonLbConfig{
				HealthyPanicThreshold: &envoy_type_v3.Percent{
					Value: 0, // disable panic threshold
				},
			}
		}
		ts, err := pr.makeEnvoyTransportSocket(dynamic.OutboundTls)
		if err != nil {
			return nil, err
		}
		envoyCluster.TransportSocket = ts
		envoyCluster.CircuitBreakers = getEnvoyCircuitBreakers(dynamicConfig.GetCircuitBreakers())
		envoyCluster.OutlierDetection = getEnvoyOutlierDetection(dynamicConfig.GetOutlierDetection())
	}

<<<<<<< HEAD
func makeEndpoint(hostportAddr *pbproxystate.HostPortAddress) (*envoy_endpoint_v3.LbEndpoint, error) {
	if hostportAddr != nil {
		return &envoy_endpoint_v3.LbEndpoint{
			HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
				Endpoint: &envoy_endpoint_v3.Endpoint{
					Address: makeAddress(hostportAddr.Host, hostportAddr.Port),
				},
			},
		}, nil
	}
	return nil, fmt.Errorf("no address specified")
}

func (pr *ProxyResources) makeXDSClusters() ([]proto.Message, error) {
	clusters := make([]proto.Message, 0)

	for _, c := range pr.proxyState.Clusters {
		clusterEndpoints := pr.proxyState.GetEndpoints()[c.GetName()]
		protoCluster, err := pr.makeEnvoyCluster(c, clusterEndpoints.GetEndpoints())
		// TODO: aggregate errors for clusters and still return any properly formed clusters.
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, protoCluster)
	}

// TODO(proxystate): In a future PR this will create clusters and add it to ProxyResources.proxyState
func (pr *ProxyResources) makeEnvoyClusterFromL4Destination(name string) error {
	return nil
=======
func (pr *ProxyResources) makeEnvoyCluster(clusterName string, eg *pbproxystate.EndpointGroup) (*envoy_cluster_v3.Cluster, error) {
	if eg != nil {
		switch t := eg.Group.(type) {
		case *pbproxystate.EndpointGroup_Dynamic:
			dynamic := eg.GetDynamic()
			return pr.makeEnvoyDynamicCluster(clusterName, dynamic)
		case *pbproxystate.EndpointGroup_Static:
			static := eg.GetStatic()
			return pr.makeEnvoyStaticCluster(clusterName, static)
		case *pbproxystate.EndpointGroup_Dns:
			dns := eg.GetDns()
			return pr.makeEnvoyDnsCluster(clusterName, dns)
		case *pbproxystate.EndpointGroup_Passthrough:
			passthrough := eg.GetPassthrough()
			return pr.makeEnvoyPassthroughCluster(clusterName, passthrough)
		default:
			return nil, fmt.Errorf("unsupported endpoint group type: %s", t)
		}
	}
	return nil, fmt.Errorf("no endpoint group")
>>>>>>> a5118be480 (cleanup duplicate cluster values)
}
