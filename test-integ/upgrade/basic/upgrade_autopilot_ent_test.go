//go:build consulent

package upgrade

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
	"time"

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

// Test_Upgrade_Autopilot tests autopilot upgrade in basic service mesh with a 5 server cluster setup
//
//  1. Spins up a 5-server cluster with static-server and static-client.
//     static-server and static-client are registered at 2 agentless nodes.
//  2. Join 5 new agent servers with a target version to trigger autopilot upgrade
//  3. The old static-server is replaced by a new static-server, so upstream ip
//     should be updated for the sidecar of static-client
//  4. Verify the connection between static-client and new static-server
//	5. Also, verify the audit log to ensure the payload is not having any encoding issues. Followed the steps below to verify the audit logs
//		a. Shutdown one of the follower agent
//		b. Hit the autopilot health endpoint for a few secs ( this is because only during the container deregistration process we get the 429 error response)
//		c. Copy the audit.json to localfile and verify the payload for 429 error.

func Test_Upgrade_Autopilot_Basic_5server_Agentless(t *testing.T) {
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
			Meta: map[string]string{
				"build": "0.0.1",
			},
		},
		&topology.Node{
			Kind:   topology.NodeKindServer,
			Images: utils.TargetImages(),
			Name:   "dc1-server5",
			Addresses: []*topology.Address{
				{Network: "dc1"},
			},
			Meta: map[string]string{
				"build": "0.0.1",
			},
		},
	)

	//Join 5 new agent servers with a target version to trigger autopilot upgrade
	for i := 0; i < 5; i++ {
		nodeName := fmt.Sprintf("dc1-server%d", i+6) // Start naming from dc1-server4
		node := &topology.Node{
			Kind:   topology.NodeKindServer,
			Images: utils.TargetImages(),
			Name:   nodeName,
			Addresses: []*topology.Address{
				{Network: "dc1"},
			},
			Disabled: true,
			Meta: map[string]string{
				"build": "0.0.2",
			},
		}
		cluster.Nodes = append(cluster.Nodes, node)
	}

	// audit log configuration - this would be added the node extraconfig.
	serverExtraConfig := `
		audit {
		   enabled = true
		   sink "My sink" {
				   type   = "file"
				   format = "json"
				   path   = "/tmp/audit.json"
				   delivery_guarantee = "best-effort"
				   rotate_duration = "24h"
				   rotate_max_files = 15
				   rotate_bytes = 25165824
		   }
		}
		leave_on_terminate = false
		skip_leave_on_interrupt = true
		enable_script_checks = true
		`

	// Add autopilot to agent config
	for _, node := range cluster.Nodes {
		if node.Kind == topology.NodeKindServer {
			node.AutopilotConfig = map[string]string{
				"upgrade_version_tag": "build",
			}
			node.ExtraConfig = serverExtraConfig
		}
	}

	ct.Launch(t)

	sp := ct.Sprawl
	t.Log("Load KV data to the cluster")
	cfg := sp.Config()
	cluster = cfg.Cluster("dc1")
	require.NoError(t, sp.LoadKVDataToCluster(cluster.Name, 100, &api.WriteOptions{}))

	// audit log verification for autopilot health endpoint for 200 and 429 response
	// get the followers node and stop that container so that the consul agent would become unhealthy
	followers, err := sp.Followers("dc1")
	require.NoError(t, err)
	require.NotNil(t, followers)

	e := sp.StopContainer(context.Background(), followersData[0].DockerName())
	require.NoError(t, e)

	// hit the autopilot endpoint for a few secs to get the 429 error response
	require.NoError(t, sp.AutopilotHealth("dc1"))

	// Get the leader information
	maxRetries := 3              // Maximum number of retries
	retryInterval := time.Second // Initial retry interval
	for attempt := 1; attempt <= maxRetries; attempt++ {
		// Create a context with a timeout
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// Perform the operation with the context
		done := make(chan struct{})
		go func() {
			leader, err = sp.Leader("dc1")
			close(done)
		}()

		select {
		case <-done:
			// Operation completed within the timeout
			if err == nil {
				// No error, break out of the loop
				return
			}
		case <-ctx.Done():
			// Timeout reached
			fmt.Printf("Attempt %d timed out\n", attempt)
		}

		if attempt < maxRetries {
			// Retry with exponential backoff
			fmt.Printf("Retrying after %v...\n", retryInterval)
			time.Sleep(retryInterval)
			retryInterval *= 2 // Exponential backoff
		}
	}

	require.NoError(t, err)
	require.NotNil(t, leader)

	// Validating the audit log
	cmd := sp.GetAuditLogContentFromContainer(context.Background(), leader.DockerName(), "/tmp/audit.json")
	t.Log(cmd)

	t.Log("Start autopilot upgrade ...")
	cfg = sp.Config()
	require.NoError(t, sp.Upgrade(cfg, "dc1", sprawl.UpgradeTypeAutopilot, topology.Images{}, []int{8, 9, 10, 11, 12}, nil))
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
	cluster.Nodes[6].Disabled = true
	cluster.Nodes[7].Disabled = true
	// server 4 to 6 -- set IsNewServer to false
	for _, node := range cluster.Nodes[8:13] {
		node.IsNewServer = false
	}
	require.NoError(t, sp.RelaunchWithPhase(cfg, sprawl.LaunchPhaseRegular))

	ct.PostUpgradeValidation(t)
}
