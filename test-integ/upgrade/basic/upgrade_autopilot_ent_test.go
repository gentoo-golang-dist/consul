//go:build consulent

package upgrade

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/hashicorp/consul/testing/deployer/sprawl"
	"github.com/hashicorp/consul/testing/deployer/topology"
)

// Test_Upgrade_Autopilot tests autopilot upgrade in basic service mesh
//
//  1. Spins up a 3-server cluster with static-server and static-client.
//     static-server and static-client are registered at 2 agentless nodes.
//  2. Join 3 new agent servers with a target versioin to trigger autopilot upgrade
//  3. The old static-server is replaced by a new static-server, so upstream ip
//     should be updated for the sidecar of static-client
//  4. Verify the connection between static-client and new static-server
func Test_Upgrade_Autopilot_Basic_Agentless(t *testing.T) {
	t.Parallel()

	ct := NewCommonTopo(t)
	ct.Cfg.Clusters[0].Nodes[0].Meta = map[string]string{
		"build": "0.0.1",
	}
	cluster := ct.Cfg.Cluster("dc1")
	cluster.Nodes = append(ct.Cfg.Clusters[0].Nodes,
		&topology.Node{
			Kind:   topology.NodeKindServer,
			Images: utils.TargetImages(),
			Name:   "dc1-server4",
			Addresses: []*topology.Address{
				{Network: "dc1"},
			},
			Disabled: true,
			Meta: map[string]string{
				"build": "0.0.2",
			},
		},
		&topology.Node{
			Kind:   topology.NodeKindServer,
			Images: utils.TargetImages(),
			Name:   "dc1-server5",
			Addresses: []*topology.Address{
				{Network: "dc1"},
			},
			Disabled: true,
			Meta: map[string]string{
				"build": "0.0.2",
			},
		},
		&topology.Node{
			Kind:   topology.NodeKindServer,
			Images: utils.TargetImages(),
			Name:   "dc1-server6",
			Addresses: []*topology.Address{
				{Network: "dc1"},
			},
			Disabled: true,
			Meta: map[string]string{
				"build": "0.0.2",
			},
		},
	)

	// Add autopilot to agent config
	for _, node := range cluster.Nodes {
		if node.Kind == topology.NodeKindServer {
			node.AutopilotConfig = map[string]string{
				"upgrade_version_tag": "build",
			}
		}
	}
	ct.Launch(t)

	sp := ct.Sprawl
	t.Log("Load KV data to the cluster")
	cfg := sp.Config()
	cluster = cfg.Cluster("dc1")
	require.NoError(t, sp.LoadKVDataToCluster(cluster.Name, 100, &api.WriteOptions{}))

	t.Log("Start autopilot upgrade ...")
	cfg = sp.Config()
	require.NoError(t, sp.Upgrade(cfg, "dc1", sprawl.UpgradeTypeAutopilot, topology.Images{}, []int{6, 7, 8}, nil))
	t.Log("Finished autopilot upgrade ...")
	// verify data is not lost
	data, err := ct.Sprawl.GetKV("dc1", "key-0", &api.QueryOptions{})
	require.NoError(t, err)
	require.NotNil(t, data)
	time.Sleep(10 * time.Second)

	// Leave servers of old version
	t.Log("Leave existing old server")
	cfg = sp.Config()
	cluster = cfg.Cluster("dc1")
	cluster.Nodes[0].Disabled = true //  server 1 -- remove existing agent server 1
	cluster.Nodes[1].Disabled = true //  server 2 -- remove existing agent server 2
	cluster.Nodes[2].Disabled = true //  server 3 -- remove existing agent server 3
	// server 4 to 6 -- set IsNewServer to false
	cluster.Nodes[6].IsNewServer = false
	cluster.Nodes[7].IsNewServer = false
	cluster.Nodes[8].IsNewServer = false
	require.NoError(t, sp.RelaunchWithPhase(cfg, sprawl.LaunchPhaseRegular))

	ct.PostUpgradeValidation(t)
}
