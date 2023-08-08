//go:build consulent
// +build consulent

package topology

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
)

// BasicClusterWithPartitionSetup sets up a scenario for testing consul partition, which consists of
//
//   - 3 server agents and
//   - 1 client agent in the partition "ap1"
//   - 1 static-server is registered in "ap1"
//   - 1 static-client is registered in "default" partition
//
// It returns objects of the accepting cluster, dialing cluster, staticServerSvc, and staticClientSvcSidecar
func BasicClusterWithPartitionSetup(t *testing.T, consulVersion string) (*libcluster.Cluster, *libcluster.BuildContext, *api.Client) {
	numServers := 3
	numClients := 1
	cluster, buildCtx, client := NewCluster(t, &ClusterConfig{
		NumServers: numServers,
		NumClients: numClients,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter:           "dc1",
			ConsulVersion:        consulVersion,
			InjectAutoEncryption: true,
		},
		ApplyDefaultProxySettings: true,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// CRUD partitions
	partition, _, err := client.Partitions().Read(ctx, "default", nil)
	require.NoError(t, err)
	fmt.Printf("%+v\n", partition)
	require.NotNil(t, partition)
	require.Equal(t, "default", partition.Name)

	// create a partition ap1
	fooPart, _, err := client.Partitions().Create(ctx, &api.Partition{Name: "ap1"}, nil)
	require.NoError(t, err)
	require.NotNil(t, fooPart)
	require.Equal(t, "ap1", fooPart.Name)

	var retryJoin []string
	for i := 0; i < numServers; i++ {
		retryJoin = append(retryJoin, fmt.Sprintf("agent-%d", i))
	}

	// add one client to partition "ap1"
	configBuiilder := libcluster.NewConfigBuilder(buildCtx).
		Client().
		Peering(true).
		Partition("ap1").
		RetryJoin(retryJoin...)
	clientConf := configBuiilder.ToAgentConfig(t)
	t.Logf("%s client config: \n%s", "dc1", clientConf.JSON)

	require.NoError(t, cluster.AddN(*clientConf, 1, true))

	clientNode := cluster.ClientsInPartition("ap1")
	clientAp1 := clientNode[0].GetClient()

	// assert members in partition
	libcluster.WaitForMembers(t, clientAp1, numServers+1)

	return cluster, nil, clientAp1
}
