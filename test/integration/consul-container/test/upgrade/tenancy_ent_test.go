//go:build consulent
// +build consulent

package upgrade

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"

	libagent "github.com/hashicorp/consul/test/integration/consul-container/libs/agent"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"

	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
)

// Test partition crud using Current Clients and Latest GA Servers
func TestLatestGAServersWithCurrentClients_PartitionCRUD(t *testing.T) {
	testLatestGAServersWithCurrentClients_TenancyCRUD(t, "Partitions",
		func(t *testing.T, client *api.Client) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			// CRUD partitions
			partition, _, err := client.Partitions().Read(ctx, "default", nil)
			require.NoError(t, err)
			require.NotNil(t, partition)
			require.Equal(t, "default", partition.Name)

			fooPartReq := api.Partition{Name: "foo-part"}
			fooPart, _, err := client.Partitions().Create(ctx, &api.Partition{Name: "foo-part"}, nil)
			require.NoError(t, err)
			require.NotNil(t, fooPart)
			require.Equal(t, "foo-part", fooPart.Name)

			partition, _, err = client.Partitions().Read(ctx, "foo-part", nil)
			require.NoError(t, err)
			require.NotNil(t, partition)
			require.Equal(t, "foo-part", partition.Name)

			fooPartReq.Description = "foo-part part"
			partition, _, err = client.Partitions().Update(ctx, &fooPartReq, nil)
			require.NoError(t, err)
			require.NotNil(t, partition)
			require.Equal(t, "foo-part", partition.Name)
			require.Equal(t, "foo-part part", partition.Description)
		},
		func(t *testing.T, client *api.Client) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			//Read partition again
			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				partition, _, err := client.Partitions().Read(ctx, "default", nil)
				require.NoError(r, err)
				require.NotNil(r, partition)
				require.Equal(r, "default", partition.Name)
			})

			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				partition, _, err := client.Partitions().Read(ctx, "foo-part", nil)
				require.NoError(r, err)
				require.NotNil(r, partition)
				require.Equal(r, "foo-part", partition.Name)
				require.Equal(r, "foo-part part", partition.Description)
			})
		},
	)
}

// Test namespace crud using Current Clients and Latest GA Servers
func TestLatestGAServersWithCurrentClients_NamespaceCRUD(t *testing.T) {
	testLatestGAServersWithCurrentClients_TenancyCRUD(t, "Namespaces",
		func(t *testing.T, client *api.Client) {
			// CRUD namespaces
			namespace, _, err := client.Namespaces().Read("default", nil)
			require.NoError(t, err)
			require.NotNil(t, namespace)
			require.Equal(t, "default", namespace.Name)

			fooNsReq := api.Namespace{Name: "foo-ns"}
			fooNs, _, err := client.Namespaces().Create(&api.Namespace{Name: "foo-ns"}, nil)
			require.NoError(t, err)
			require.NotNil(t, fooNs)
			require.Equal(t, "foo-ns", fooNs.Name)

			namespace, _, err = client.Namespaces().Read("foo-ns", nil)
			require.NoError(t, err)
			require.NotNil(t, namespace)
			require.Equal(t, "foo-ns", namespace.Name)

			fooNsReq.Description = "foo-ns ns"
			namespace, _, err = client.Namespaces().Update(&fooNsReq, nil)
			require.NoError(t, err)
			require.NotNil(t, namespace)
			require.Equal(t, "foo-ns", namespace.Name)
			require.Equal(t, "foo-ns ns", namespace.Description)
		},
		func(t *testing.T, client *api.Client) {
			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				namespace, _, err := client.Namespaces().Read("default", nil)
				require.NoError(r, err)
				require.NotNil(r, namespace)
				require.Equal(r, "default", namespace.Name)
			})
			retry.RunWith(libcluster.LongFailer(), t, func(r *retry.R) {
				namespace, _, err := client.Namespaces().Read("foo-ns", nil)
				require.NoError(r, err)
				require.NotNil(r, namespace)
				require.Equal(r, "foo-ns", namespace.Name)
				require.Equal(r, "foo-ns ns", namespace.Description)
			})
		},
	)
}

func testLatestGAServersWithCurrentClients_TenancyCRUD(
	t *testing.T,
	tenancyName string,
	createFn func(t *testing.T, client *api.Client),
	readFn func(t *testing.T, client *api.Client),
) {
	const (
		numServers = 3
		numClients = 2
	)

	var (
		Cluster *libcluster.Cluster
		Clients []libagent.Agent

		client *api.Client
	)
	testutil.RunStep(t, "Create initial cluster", func(t *testing.T) {
		Cluster = serversCluster(t, numServers, *utils.LatestVersion, *utils.LatestImage)
		Clients = clientsCreate(t, numClients, *utils.LatestVersion, *utils.LatestImage, Cluster)

		require.NoError(t, Cluster.Join(Clients))

		client = Clients[0].GetClient()

		libcluster.WaitForLeader(t, Cluster, client)
		libcluster.WaitForMembers(t, client, 5)
	})

	testutil.RunStep(t, "Create "+tenancyName, func(t *testing.T) {
		createFn(t, client)
	})

	ctx := context.Background()

	var snapshot io.ReadCloser
	testutil.RunStep(t, "Save snapshot", func(t *testing.T) {
		var err error
		snapshot, _, err = client.Snapshot().Save(nil)
		require.NoError(t, err)
	})

	testutil.RunStep(t, "Check "+tenancyName+" after upgrade", func(t *testing.T) {
		// Upgrade nodes
		leader, err := Cluster.Leader()
		require.NoError(t, err)

		var leaderIdx int
		for idx, n := range Cluster.Agents {
			conf := n.GetConfig()

			if conf.Version != *utils.TargetImage && n != leader {
				selfBefore, err := n.GetClient().Agent().Self()
				require.NoError(t, err)

				conf.Version = *utils.TargetImage
				require.NoError(t, n.Upgrade(ctx, conf, idx))

				selfAfter, err := n.GetClient().Agent().Self()
				require.NoError(t, err)
				require.NotEqual(t, selfBefore["Config"]["Version"], selfAfter["Config"]["Version"])

				libcluster.WaitForLeader(t, Cluster, nil)
				libcluster.WaitForMembers(t, Clients[0].GetClient(), 5)
			}
			if conf.Version != *utils.TargetImage && n == leader {
				leaderIdx = idx
			}
		}

		//get the client again as it changed after upgrade.
		client := Clients[0].GetClient()
		libcluster.WaitForLeader(t, Cluster, client)

		// upgrade the leader
		conf := leader.GetConfig()
		selfBefore, err := leader.GetClient().Agent().Self()
		require.NoError(t, err)

		conf.Version = *utils.TargetImage
		require.NoError(t, leader.Upgrade(ctx, conf, leaderIdx))

		selfAfter, err := leader.GetClient().Agent().Self()
		require.NoError(t, err)
		require.NotEqual(t, selfBefore["Config"]["Version"], selfAfter["Config"]["Version"])

		libcluster.WaitForLeader(t, Cluster, client)
		libcluster.WaitForMembers(t, client, 5)

		// Read data again
		readFn(t, client)
	})

	// Terminate the cluster for the snapshot test
	testutil.RunStep(t, "Terminate the cluster", func(t *testing.T) {
		require.NoError(t, Cluster.Terminate())
	})

	testutil.RunStep(t, "Restore saved snapshot", func(t *testing.T) {
		const (
			numServers = 3
			numClients = 2
		)

		//Create a cluster from scratch
		Cluster := serversCluster(t, numServers, *utils.TargetVersion, *utils.TargetImage)
		Clients := clientsCreate(t, numClients, *utils.LatestVersion, *utils.LatestImage, Cluster)

		require.NoError(t, Cluster.Join(Clients))

		client := Clients[0].GetClient()

		libcluster.WaitForLeader(t, Cluster, client)
		libcluster.WaitForMembers(t, client, 5)

		//Restore the saved snapshot
		require.NoError(t, client.Snapshot().Restore(nil, snapshot))

		libcluster.WaitForLeader(t, Cluster, client)

		//make sure we still have the right data
		readFn(t, client)
	})
}
