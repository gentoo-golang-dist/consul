//go:build consulent
// +build consulent

package xds

import (
	testinf "github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/agent/proxycfg"
)

func getEnterpriseGoldenTestCases() []goldenTestCase {
	return []goldenTestCase{
		{
			name:   "enterprise-mesh-gateway-partitioned",
			create: proxycfg.TestConfigSnapshotMeshGateway_Partitions,
		},
		{
			name: "enterprise-proxy-cross-partition-mgw",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshot_Partitions(t, true, nil, nil)
			},
		},
		{
			name: "enterprise-mesh-gateway-with-exported-peered-services-http-with-splitter-crossing-partitions",
			create: func(t testinf.T) *proxycfg.ConfigSnapshot {
				return proxycfg.TestConfigSnapshotPeeredMeshGateway_WithCrossPartitionChain(t)
			},
		},
	}
}
