//go:build consulent
// +build consulent

package agent

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func TestAgent_sidecarServiceFromNodeService_namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	tests := []struct {
		name   string
		sd     *structs.ServiceDefinition
		wantNS *structs.NodeService
	}{
		{
			name: "inherit namespace from outer service definition",
			sd: &structs.ServiceDefinition{
				ID:   "web1",
				Name: "web",
				Port: 1111,
				Connect: &structs.ServiceConnect{
					SidecarService: &structs.ServiceDefinition{
						Proxy: &structs.ConnectProxyConfig{
							Upstreams: []structs.Upstream{
								{
									DestinationName: "upstream-service",
									LocalBindPort:   5000,
								},
							},
						},
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{
					Namespace: "test-ns",
				},
			},
			wantNS: &structs.NodeService{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: pbpartition.DefaultName,
					Namespace: "test-ns",
				},
				Kind:                       structs.ServiceKindConnectProxy,
				ID:                         "web1-sidecar-proxy",
				Service:                    "web-sidecar-proxy",
				Port:                       21000,
				LocallyRegisteredAsSidecar: true,
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					DestinationServiceID:   "web1",
					LocalServiceAddress:    "127.0.0.1",
					LocalServicePort:       1111,
					Upstreams: []structs.Upstream{
						{
							DestinationType:      "service",
							DestinationNamespace: "test-ns",
							DestinationPartition: "default",
							DestinationName:      "upstream-service",
							LocalBindPort:        5000,
						},
					},
				},
			},
		},
		{
			name: "do not inherit namespace if upstream has one defined",
			sd: &structs.ServiceDefinition{
				ID:   "web1",
				Name: "web",
				Port: 1111,
				Connect: &structs.ServiceConnect{
					SidecarService: &structs.ServiceDefinition{
						Proxy: &structs.ConnectProxyConfig{
							Upstreams: []structs.Upstream{
								{
									DestinationName:      "upstream-service",
									LocalBindPort:        5000,
									DestinationNamespace: "upstream-ns",
									DestinationPartition: "default",
								},
							},
						},
					},
				},
				EnterpriseMeta: structs.EnterpriseMeta{
					Namespace: "test-ns",
				},
			},
			wantNS: &structs.NodeService{
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: pbpartition.DefaultName,
					Namespace: "test-ns",
				},
				Kind:                       structs.ServiceKindConnectProxy,
				ID:                         "web1-sidecar-proxy",
				Service:                    "web-sidecar-proxy",
				Port:                       21000,
				LocallyRegisteredAsSidecar: true,
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
					DestinationServiceID:   "web1",
					LocalServiceAddress:    "127.0.0.1",
					LocalServicePort:       1111,
					Upstreams: []structs.Upstream{
						{
							DestinationType:      "service",
							DestinationNamespace: "upstream-ns",
							DestinationPartition: "default",
							DestinationName:      "upstream-service",
							LocalBindPort:        5000,
						},
					},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			require := require.New(t)
			a := StartTestAgent(t, TestAgent{Name: "jones"})
			defer a.Shutdown()

			ns := tt.sd.NodeService()
			err := ns.Validate()
			require.NoError(err, "Invalid test case - NodeService must validate")

			gotNS, _, _, err := a.sidecarServiceFromNodeService(ns, "")

			require.NoError(err)
			require.Equal(tt.wantNS, gotNS)
		})
	}
}
