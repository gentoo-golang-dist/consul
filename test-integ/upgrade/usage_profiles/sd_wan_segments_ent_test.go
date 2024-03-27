//go:build consulent

package usage_profiles

import (
	"crypto/rand"
	"fmt"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/test-integ/topoutil"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/hashicorp/consul/testing/deployer/sprawl"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
)

const (
	// The long term support version
	ltsVersion = "1.15.7"

	globalManagmentPolicyID  = "00000000-0000-0000-0000-000000000001"
	anonymousTokenAccessorID = "00000000-0000-0000-0000-000000000002"
)

// Test_Upgrade_ServiceDiscovery_Wan_Segment test upgrade from a source version
// to a specified long term support version
// Clusters:
//   - 3 network segments (default, alpha, beta), 3 client agents per segments
//   - each cluster is federated with the other two through network area
//
// Workload: service discovery (no mesh) (TODO)
func Test_Upgrade_ServiceDiscovery_Wan_Segment(t *testing.T) {

	// NOTE: this test is flaky due to the resources involved in the test
	// For any upgrade from 1.10 to LTS, e.g., 1.15.x, please manually
	// run the test
	t.Skip()
	utils.LatestVersion = "1.10.8"
	utils.TargetVersion = ltsVersion

	dc1, err := createClusterTopology("dc1")
	require.NoError(t, err)
	t.Log("Created topology:", dc1.Name, "enterprise:", utils.IsEnterprise())

	dc2, err := createClusterTopology("dc2")
	require.NoError(t, err)
	t.Log("Created topology:", dc2.Name, "enterprise:", utils.IsEnterprise())

	dc3, err := createClusterTopology("dc3")
	require.NoError(t, err)
	t.Log("Created topology:", dc3.Name, "enterprise:", utils.IsEnterprise())

	toplogyConfig := &topology.Config{
		Networks: []*topology.Network{
			{Name: "wan", Type: "wan"},
			{Name: dc1.Name},
			{Name: dc2.Name},
			{Name: dc3.Name},
		},
		Clusters: []*topology.Cluster{dc1, dc2, dc3},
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
			{
				Primary: topology.PeerCluster{
					Name: dc1.Name,
				},
				Secondary: topology.PeerCluster{
					Name: dc3.Name,
				},
			},
			{
				Primary: topology.PeerCluster{
					Name: dc3.Name,
				},
				Secondary: topology.PeerCluster{
					Name: dc2.Name,
				},
			},
		},
	}
	sp := sprawltest.Launch(t, toplogyConfig)

	validation := registerWorkloadToTopology(t, sp)
	err = validation()
	require.NoError(t, err)

	cfg := sp.Config()
	require.NoError(t, sp.Upgrade(cfg, "dc1", sprawl.UpgradeTypeStandard, utils.TargetImages(), nil, validation))
	require.NoError(t, sp.Upgrade(cfg, "dc2", sprawl.UpgradeTypeStandard, utils.TargetImages(), nil, validation))
	require.NoError(t, sp.Upgrade(cfg, "dc3", sprawl.UpgradeTypeStandard, utils.TargetImages(), nil, validation))

	t.Log("Finished standard upgrade ...")

	// Post upgrade validation
	err = validation()
	require.NoError(t, err)
}

// registerWorkloadToTopology register workload to the topology
// and return a validation function
//
// Workload:
// - node level health check on every nodes in the cluster
// - ACL tokens
// - KV data (TODO)
func registerWorkloadToTopology(t *testing.T, sp *sprawl.Sprawl) func() error {
	// Register workload
	asserter := topoutil.NewAsserter(sp)

	// Register node level health check on every nodes in the cluster
	nodeCheckName := "node_script_health_check"
	nodeScriptHealthCheck := api.AgentCheckRegistration{
		Name: nodeCheckName,
		AgentServiceCheck: api.AgentServiceCheck{
			Name:     "Always passing",
			Args:     []string{"/bin/sh", "-c", "exit 0"},
			Interval: "10s",
		},
	}

	for _, cluster := range sp.Config().Clusters {
		for _, node := range cluster.Nodes {
			consulCli, err := sp.APIClientForNode(cluster.Name, node.ID(), "")
			require.NoError(t, err)

			agent := consulCli.Agent()
			err = agent.CheckRegister(&nodeScriptHealthCheck)
			require.NoError(t, err)
		}
	}

	// Register ACL tokens for reading/modifying KV and service data
	customPolicyRule := `
key_prefix "" {
	policy = "write"
}
agent_prefix "" {
	policy = "write"
}
node_prefix "" {
	policy = "write"
}
service_prefix "" {
	policy = "write"
}
`
	// Store all the tokens pre-upgrade in clusterTokens for post-upgrade validation
	clusterTokens := map[string]map[string]*api.ACLToken{}
	const customTokenName = "custom-token"
	for _, cluster := range sp.Config().Clusters {
		client, err := sp.APIClientForCluster(cluster.Name, "")
		require.NoError(t, err)
		acl := client.ACL()
		policy, _, err := acl.PolicyCreate(
			&api.ACLPolicy{
				Name:  "KV-read-write-policy",
				Rules: customPolicyRule,
			},
			&api.WriteOptions{},
		)
		require.NoError(t, err)

		token := &api.ACLToken{
			Description: "KV read/write token",
			Policies:    []*api.ACLTokenPolicyLink{{ID: policy.ID}},
		}
		token, _, err = acl.TokenCreate(token, &api.WriteOptions{})
		require.NoError(t, err)

		clusterTokens[cluster.Name] = map[string]*api.ACLToken{
			customTokenName: token,
		}

		// retrieve the bootstrap token and there must be only one
		tokenFilter := api.ACLTokenFilterOptions{
			Policy: globalManagmentPolicyID,
		}
		tokenEntries, _, err := acl.TokenListFiltered(tokenFilter, &api.QueryOptions{})
		require.NoError(t, err)
		require.Equal(t, 1, len(tokenEntries))
		bootstrapToken, _, err := acl.TokenRead(tokenEntries[0].AccessorID, &api.QueryOptions{})
		require.NoError(t, err)
		require.NotEmpty(t, bootstrapToken)
		clusterTokens[cluster.Name][bootstrapToken.AccessorID] = bootstrapToken

		// retrieve the anonymous token and there must be only one
		anonymousToken, _, err := acl.TokenRead(anonymousTokenAccessorID, &api.QueryOptions{})
		clusterTokens[cluster.Name][anonymousToken.AccessorID] = anonymousToken
		require.NoError(t, err)
	}
	// KV data: 3 KV entries:  40 bytes, 400 bytes, 4k bytes
	ClusterKVs := map[string]map[string][]byte{}
	writeKvWithSize := func(name string, kvapi *api.KV, size int) error {
		key := fmt.Sprintf("key-size-%d", size)
		ClusterKVs[name][key] = make([]byte, size)
		_, err := rand.Read(ClusterKVs[name][key])
		if err != nil {
			return fmt.Errorf("failed to generate random bytes: %w", err)
		}
		_, err = kvapi.Put(&api.KVPair{Key: key, Value: ClusterKVs[name][key]}, &api.WriteOptions{})
		if err != nil {
			return fmt.Errorf("failed to write KV: %w", err)
		}
		return nil
	}
	for _, cluster := range sp.Config().Clusters {
		ClusterKVs[cluster.Name] = map[string][]byte{}
		client, err := sp.APIClientForCluster(cluster.Name, clusterTokens[cluster.Name][customTokenName].SecretID)
		require.NoError(t, err)
		err = writeKvWithSize(cluster.Name, client.KV(), 40)
		require.NoError(t, err)
		err = writeKvWithSize(cluster.Name, client.KV(), 400)
		require.NoError(t, err)
		err = writeKvWithSize(cluster.Name, client.KV(), 4000)
		require.NoError(t, err)
	}

	// Create service discovery data in each cluster
	const (
		// 2 instances of each service
		instancesPerService = 2
	)

	// expectedServiceInstances points to the service definition file path and
	// the expected number of instances and checks
	expectedServiceInstances := map[string]struct {
		serviceDefinitionFilePath string
		expectedInstances         int
		expectedChecks            int
	}{
		"shared-msp-fleetwide-layer-health": {
			serviceDefinitionFilePath: "./testdata/service-5a.json",
			expectedInstances:         instancesPerService,
			expectedChecks:            12,
		},
		"shared-msp-base-health": {
			serviceDefinitionFilePath: "./testdata/service-5b.json",
			expectedInstances:         instancesPerService,
			expectedChecks:            16,
		},
		"envoy-control-srv-c200": {
			serviceDefinitionFilePath: "./testdata/service-5d.json",
			expectedInstances:         instancesPerService,
			expectedChecks:            3,
		},
		"log-collector-tcp-check": {
			serviceDefinitionFilePath: "./testdata/service-5e.json",
			expectedInstances:         instancesPerService,
			expectedChecks:            3,
		},
	}

	clusterServices := map[string]map[string][]*api.ServiceEntry{}
	registerServiceAtNode := func(cluster *topology.Cluster, node *topology.Node, serviceDefinition string) {
		nodeAddr, err := sp.LocalAddressForNode(cluster.Name, node.ID())
		require.NoError(t, err)
		clusterhttpClient, err := sp.HTTPClientForCluster(cluster.Name)
		require.NoError(t, err)

		// Register the service with http request rather than using API client
		// since API client is based on the current main version instead of the version
		// upgrade from
		err = topoutil.RequestRegisterService(clusterhttpClient, fmt.Sprintf("http://%s:8500", nodeAddr),
			serviceDefinition, clusterTokens[cluster.Name][customTokenName].SecretID)
		require.NoError(t, err)
	}
	for _, cluster := range sp.Config().Clusters {
		clusterServices[cluster.Name] = map[string][]*api.ServiceEntry{}
		for serviceName, service := range expectedServiceInstances {
			dat, err := os.ReadFile(service.serviceDefinitionFilePath)
			require.NoError(t, err)

			// Register 2 instances of each service: one in segment alpha, one in segment beta
			node := cluster.FirstClient("alpha")
			require.NotNil(t, node)
			registerServiceAtNode(cluster, node, string(dat))

			node = cluster.FirstClient("beta")
			require.NotNil(t, node)
			registerServiceAtNode(cluster, node, string(dat))

			// store the service entries for post-upgrade validation
			clusterServices[cluster.Name][serviceName] = asserter.HealthServiceEntries(t, cluster.Name, node, serviceName, false, &api.QueryOptions{}, service.expectedInstances, service.expectedChecks)
		}
	}

	// construct a validation func to be called after upgrade
	validationFunc := func() error {
		// Make sure node checks can be retrieved from all nodes
		for _, cluster := range sp.Config().Clusters {
			for _, node := range cluster.Nodes {
				consulCli, err := sp.APIClientForNode(cluster.Name, node.ID(), "")
				require.NoError(t, err)

				agent := consulCli.Agent()
				checks, err := agent.Checks()
				require.NoError(t, err)
				require.NotEmpty(t, checks)

				checkFound := false
				for _, check := range checks {
					if check.Name == nodeCheckName {
						checkFound = true
					}
				}
				if !checkFound {
					return fmt.Errorf("node check %s not found at node %s", nodeCheckName, node.ID())
				}
			}
		}

		// Make sure tokens can be retrieved from all clusters
		for _, cluster := range sp.Config().Clusters {
			tokens := clusterTokens[cluster.Name]
			for _, node := range cluster.Nodes {
				for _, token := range tokens {
					asserter.TokenExist(t, cluster.Name, node, token)
				}
			}
		}

		// Make sure KV can be retrieved from all clusters
		for _, cluster := range sp.Config().Clusters {
			for _, node := range cluster.Nodes {
				client, err := sp.APIClientForNode(cluster.Name, node.ID(), "")
				require.NoError(t, err)
				kvapi := client.KV()
				require.NoError(t, err)

				for key, value := range ClusterKVs[cluster.Name] {
					data, _, err := kvapi.Get(key, &api.QueryOptions{})
					require.NoError(t, err)
					require.True(t, cmp.Equal(data.Value, value))
				}
			}
		}

		// Make sure services can be retrieved from all clusters and unchanged
		for _, cluster := range sp.Config().Clusters {
			for _, node := range cluster.Nodes {
				for serviceName, serviceEntries := range clusterServices[cluster.Name] {
					asserter.HealthServiceEntries(t, cluster.Name, node, serviceName, false, &api.QueryOptions{}, instancesPerService, len(serviceEntries[0].Checks))
				}
			}
		}
		return nil
	}

	return validationFunc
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
			{
				Kind: topology.NodeKindServer,
				Name: fmt.Sprintf("%s-server2", dcName),
				Addresses: []*topology.Address{
					{Network: dcName},
					{Network: "wan"},
				},
				ExtraConfig: serverExtraConfig,
			},
			{
				Kind: topology.NodeKindServer,
				Name: fmt.Sprintf("%s-server3", dcName),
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

	clientExtraConfig := `
enable_script_checks       = true
enable_local_script_checks = true
disable_remote_exec        = true
disable_update_check       = true
`

	namePrefix := fmt.Sprintf("%s", dcName)
	if segment != nil {
		namePrefix = fmt.Sprintf("%s-%s", namePrefix, segment.Name)
	}

	for i := 1; i <= count; i++ {
		node := &topology.Node{
			Name:        fmt.Sprintf("%s-client%d", namePrefix, i),
			Kind:        topology.NodeKindClient,
			ExtraConfig: clientExtraConfig,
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
