package xdsv2

import (
	envoy_cluster_v3 "github.com/envoyproxy/go-control-plane/envoy/config/cluster/v3"
	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	envoy_type_v3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	pbmesh "github.com/hashicorp/consul/proto-public/pbmesh/v1alpha1"
	"google.golang.org/protobuf/proto"
)

// TODO(proxystate): In a future PR this will create clusters and add it to ProxyResources.proxyState
func (pr *ProxyResources) makeEnvoyClusterFromL4Destination(name string) error {
	return nil
}

func getEnvoyClusterTypeFromClusterResource(cluster *pbmesh.Cluster) *envoy_cluster_v3.Cluster_Type {
	if cluster.GetEndpointGroup().GetDynamic() != nil {
		return &envoy_cluster_v3.Cluster_Type{Type: envoy_cluster_v3.Cluster_EDS}
	} else if cluster.GetEndpointGroup().GetPassthrough() != nil {
		return &envoy_cluster_v3.Cluster_Type{Type: envoy_cluster_v3.Cluster_ORIGINAL_DST}
	}
	return &envoy_cluster_v3.Cluster_Type{Type: envoy_cluster_v3.Cluster_STATIC}
}

func getEnvoyOutlierFromDynamicEndpointGroupConfig(config *pbmesh.DynamicEndpointGroupConfig) *envoy_cluster_v3.OutlierDetection {
	return &envoy_cluster_v3.OutlierDetection{}
}

func getEnvoyCircuitBreakersFromDynamicEndpointGroupConfig(config *pbmesh.DynamicEndpointGroupConfig) *envoy_cluster_v3.CircuitBreakers {
	return &envoy_cluster_v3.CircuitBreakers{}
}

func (pr *ProxyResources) makeEnvoyCluster(cluster *pbmesh.Cluster, endpoints []*pbmesh.Endpoint) (*envoy_cluster_v3.Cluster, error) {
	clusterDiscoveryType := getEnvoyClusterTypeFromClusterResource(cluster)
	envoyCluster := &envoy_cluster_v3.Cluster{
		Name:                 cluster.GetName(),
		ClusterDiscoveryType: clusterDiscoveryType,
		AltStatName:          cluster.GetAltStatName(),
	}
	if clusterDiscoveryType.Type == envoy_cluster_v3.Cluster_STATIC {
		envoyCluster.LoadAssignment = makeEnvoyClusterLoadAssignment(cluster.GetName(), endpoints)
		envoyCluster.ConnectTimeout = cluster.GetEndpointGroup().GetStatic().GetConfig().GetConnectTimeout()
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
		envoyCluster.CircuitBreakers = getEnvoyCircuitBreakersFromDynamicEndpointGroupConfig(dynamicConfig)
		envoyCluster.OutlierDetection = getEnvoyOutlierFromDynamicEndpointGroupConfig(dynamicConfig)
	}

	return envoyCluster, nil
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

	return clusters, nil
}
