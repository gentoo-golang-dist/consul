//go:build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestValidateSupportedIdentityScopesForServiceInCertificate(t *testing.T) {
	config := DefaultConfig()
	manager := NewCAManager(nil, nil, testutil.Logger(t), config)

	tests := []struct {
		name      string
		expectErr string
		namespace string
		service   string
		partition string
	}{
		{
			name:      "non_default_namespace_and_partition_supported_for_service",
			namespace: "test-namespace",
			service:   "test-service",
			partition: "test-partition",
		},
		{
			name:      "default_namespace_and_partition_supported_for_service",
			namespace: "default",
			service:   "test-service",
			partition: "default",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spiffeIDService := &connect.SpiffeIDService{
				Host:       config.NodeName,
				Datacenter: config.Datacenter,
				Namespace:  tc.namespace,
				Service:    tc.service,
				Partition:  tc.partition,
			}
			err := manager.validateSupportedIdentityScopesInCertificate(spiffeIDService)
			require.NoError(t, err)
		})
	}
}

func TestValidateSupportedIdentityScopesForMeshGatewayInCertificate(t *testing.T) {
	config := DefaultConfig()
	manager := NewCAManager(nil, nil, testutil.Logger(t), config)

	tests := []struct {
		name      string
		partition string
	}{
		{
			name:      "non_default_partition_supported_for_mesh_gateway",
			partition: "test-partition",
		},
		{
			name:      "default_partition_supported_for_mesh_gateway",
			partition: "default",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spiffeIDMeshGateway := &connect.SpiffeIDMeshGateway{
				Host:       config.NodeName,
				Datacenter: config.Datacenter,
				Partition:  tc.partition,
			}
			err := manager.validateSupportedIdentityScopesInCertificate(spiffeIDMeshGateway)
			require.NoError(t, err)
		})
	}
}
