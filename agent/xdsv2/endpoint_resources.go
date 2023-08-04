package xdsv2

import (
	envoy_endpoint_v3 "github.com/envoyproxy/go-control-plane/envoy/config/endpoint/v3"
	"github.com/hashicorp/consul/agent/xds/response"
	pbmesh "github.com/hashicorp/consul/proto-public/pbmesh/v1alpha1"
)

func makeEnvoyEndpoint(host string, port int) *envoy_endpoint_v3.LbEndpoint {
	return &envoy_endpoint_v3.LbEndpoint{
		HostIdentifier: &envoy_endpoint_v3.LbEndpoint_Endpoint{
			Endpoint: &envoy_endpoint_v3.Endpoint{
				Address: response.MakeAddress(host, port),
			},
		},
	}
}

func makeEnvoyClusterLoadAssignment(clusterName string, endpoints []*pbmesh.Endpoint) *envoy_endpoint_v3.ClusterLoadAssignment {
	localityLbEndpoints := make([]*envoy_endpoint_v3.LocalityLbEndpoints, 0, len(endpoints))
	for _, endpoint := range endpoints {
		localityLbEndpoints = append(localityLbEndpoints, &envoy_endpoint_v3.LocalityLbEndpoints{
			LbEndpoints: []*envoy_endpoint_v3.LbEndpoint{makeEnvoyEndpoint(endpoint.GetHostPort().GetHost(), int(endpoint.GetHostPort().Port))},
		})
	}
	return &envoy_endpoint_v3.ClusterLoadAssignment{
		ClusterName: clusterName,
		Endpoints:   localityLbEndpoints,
	}

}
