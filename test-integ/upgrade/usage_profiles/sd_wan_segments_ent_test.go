//go:build consulent

package usage_profiles

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/hashicorp/consul/testing/deployer/sprawl"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
)

const (
	// The long term support version
	ltsVersion = "1.15.7"
)

// Test_Upgrade_ServiceDiscovery_Wan_Segment test upgrade from a source version
// to a specified long term support version
// Clusters:
//   - 3 network segments (default, alpha, beta), 3 client agents per segments
//   - each cluster is federated with the other two through network area
//
// Workload: service discovery (no mesh) (TODO)
func Test_Upgrade_ServiceDiscovery_Wan_Segment(t *testing.T) {
	utils.LatestVersion = "1.10.8"
	utils.TargetVersion = ltsVersion

	dc1, err := createClusterTopology("dc1")
	require.NoError(t, err)
	t.Log("Created topology:", dc1.Name, "enterprise:", utils.IsEnterprise())

	dc2, err := createClusterTopology("dc2")
	require.NoError(t, err)
	t.Log("Created topology:", dc2.Name, "enterprise:", utils.IsEnterprise())

	toplogyConfig := &topology.Config{
		Networks: []*topology.Network{
			{Name: "wan", Type: "wan"},
			{Name: dc1.Name},
			{Name: dc2.Name},
		},
		Clusters: []*topology.Cluster{dc1, dc2},
		NetworkAreas: []*topology.NetworkArea{
			// dc1 and dc2 are federated through network area
			{
				Primary: topology.PeerCluster{
					Name: dc1.Name,
				},
				Secondary: topology.PeerCluster{
					Name: dc2.Name,
				},
			},
		},
	}
	sp := sprawltest.Launch(t, toplogyConfig)

	cfg := sp.Config()
	require.NoError(t, sp.Upgrade(cfg, "dc1", sprawl.UpgradeTypeStandard, utils.TargetImages(), nil))
	require.NoError(t, sp.Upgrade(cfg, "dc2", sprawl.UpgradeTypeStandard, utils.TargetImages(), nil))
	t.Log("Finished standard upgrade ...")
}

func createClusterTopology(dcName string) (*topology.Cluster, error) {
	serverExtraConfig := `
dns_config {
	allow_stale = true
	enable_truncate = true
	only_passing = true
	node_ttl = "60s"
	service_ttl {
		"*" = "15s"
	}
	enable_additional_node_meta_txt = false
}
limits {
	rpc_rate                  = 1000
	rpc_max_burst             = 3000
	http_max_conns_per_client = 1000
}

enable_script_checks       = true
enable_local_script_checks = true
disable_remote_exec        = true
disable_update_check       = true
`
	clu := &topology.Cluster{
		Name:   dcName,
		Images: utils.LatestImages(),
		Nodes: []*topology.Node{
			{
				Kind: topology.NodeKindServer,
				Name: fmt.Sprintf("%s-server1", dcName),
				Addresses: []*topology.Address{
					{Network: dcName},
					{Network: "wan"},
				},
				ExtraConfig: serverExtraConfig,
			},
		},
		DisableGossipEncryption: true,
		Enterprise:              utils.IsEnterprise(),
		Segments: map[string]int{
			"alpha": 8303,
			"beta":  8304,
		},
	}

	clientAgentsPerSegment := 3
	// Create 3 client agents in default segment
	nodes := createClientAgentNodes(clientAgentsPerSegment, dcName, nil)
	clu.Nodes = append(clu.Nodes, nodes...)

	// Create 3 client agents in segment alpha
	nodes = createClientAgentNodes(clientAgentsPerSegment, dcName, &topology.NetworkSegment{
		Name: "alpha",
		Port: 8303,
	})
	clu.Nodes = append(clu.Nodes, nodes...)

	// Create 3 client agents in segment beta
	nodes = createClientAgentNodes(clientAgentsPerSegment, dcName, &topology.NetworkSegment{
		Name: "beta",
		Port: 8304,
	})
	clu.Nodes = append(clu.Nodes, nodes...)

	return clu, nil
}

// createClientAgentNodes create nodes in the given dc and segment
// if segment is nil, the client is added to the default segment
func createClientAgentNodes(count int, dcName string, segment *topology.NetworkSegment) []*topology.Node {
	nodes := []*topology.Node{}

	namePrefix := fmt.Sprintf("%s", dcName)
	if segment != nil {
		namePrefix = fmt.Sprintf("%s-%s", namePrefix, segment.Name)
	}

	for i := 1; i <= count; i++ {
		node := &topology.Node{
			Name: fmt.Sprintf("%s-client%d", namePrefix, i),
			Kind: topology.NodeKindClient,
		}
		if segment != nil {
			node.Segment = &topology.NetworkSegment{
				Name: segment.Name,
				Port: segment.Port,
			}
		}

		nodes = append(nodes, node)
	}

	return nodes
}
