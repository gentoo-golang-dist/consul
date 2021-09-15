// +build consulent

package envoy

import "github.com/hashicorp/consul/agent/xds"

// enterpriseGenerateConfigTestCases returns enterprise-only configurations to
// test in TestGenerateConfig.
func enterpriseGenerateConfigTestCases() []generateConfigTestCase {
	return []generateConfigTestCase{
		{
			Name:              "defaults-ent",
			Flags:             []string{"-proxy-id", "test-proxy"},
			NamespacesEnabled: true,
			WantArgs: BootstrapTplArgs{
				EnvoyVersion: defaultEnvoyVersion,
				ProxyCluster: "test-proxy",
				ProxyID:      "test-proxy",
				// We don't know this til after the lookup so it will be empty in the
				// initial args call we are testing here.
				ProxySourceService: "",
				GRPC: GRPC{
					AgentAddress: "127.0.0.1",
					AgentPort:    "8502", // Note this is the gRPC port
				},
				AdminAccessLogPath:    "/dev/null",
				AdminBindAddress:      "127.0.0.1",
				AdminBindPort:         "19000",
				LocalAgentClusterName: xds.LocalAgentClusterName,
				// Namespace and partition are not set in ENV or args so it will be empty here. But the
				// final output _should_ include the actual namespace and partition (default) for the
				// service returned by the agent - see the golden file which should have
				// a stats tag for the default ns.
				Namespace:            "",
				Partition:            "",
				PrometheusScrapePath: "/metrics",
			},
		},
		{
			Name:              "explicit-namespace-ent",
			Flags:             []string{"-proxy-id", "test-proxy"},
			Env:               []string{"CONSUL_NAMESPACE=test-ns", "CONSUL_PARTITION=test-ap"},
			NamespacesEnabled: true,
			WantArgs: BootstrapTplArgs{
				EnvoyVersion: defaultEnvoyVersion,
				ProxyCluster: "test-proxy",
				ProxyID:      "test-proxy",
				// We don't know this til after the lookup so it will be empty in the
				// initial args call we are testing here.
				ProxySourceService: "",
				GRPC: GRPC{
					AgentAddress: "127.0.0.1",
					AgentPort:    "8502", // Note this is the gRPC port
				},
				AdminAccessLogPath:    "/dev/null",
				AdminBindAddress:      "127.0.0.1",
				AdminBindPort:         "19000",
				LocalAgentClusterName: xds.LocalAgentClusterName,
				Namespace:             "test-ns",
				Partition:             "test-ap",
				PrometheusScrapePath:  "/metrics",
			},
		},
	}
}
