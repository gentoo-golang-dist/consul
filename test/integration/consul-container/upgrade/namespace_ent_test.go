//go:build consulent
// +build consulent

package upgrade

import (
	"context"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/stretchr/testify/require"
	"testing"
)

// Test namespace crud using Current Clients and Latest GA Servers
func TestLatestGAServersWithCurrentClients_NamespaceCRUD(t *testing.T) {

	numServers := 3
	Cluster, err := serversCluster(t, numServers, *latestImage)
	require.NoError(t, err)
	numClients := 2
	Clients, err := clientsCreate(numClients, *latestImage)
	client := Clients[0].GetClient()
	err = Cluster.AddNodes(Clients)
	retry.RunWith(&retry.Timer{Timeout: retryTimeout, Wait: retryFrequency}, t, func(r *retry.R) {
		leader, err := Cluster.Leader()
		require.NoError(r, err)
		require.NotEmpty(r, leader)
		members, err := client.Agent().Members(false)
		require.Len(r, members, 5)
	})
	ctx := context.Background()
	t.Run("Namespace Create", func(t *testing.T) {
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
	})

	snapshot, _, err := client.Snapshot().Save(nil)
	require.NoError(t, err)

	t.Run("Check Namespaces after upgrade", func(t *testing.T) {
		// Upgrade nodes
		leader, err := Cluster.Leader()
		require.NoError(t, err)
		for _, n := range Cluster.Nodes {
			conf := n.GetConfig()

			if conf.Version != *targetImage && n != leader {
				selfBefore, err := n.GetClient().Agent().Self()
				require.NoError(t, err)
				conf.Version = *targetImage
				err = n.Upgrade(ctx, conf)
				require.NoError(t, err)
				selfAfter, err := n.GetClient().Agent().Self()
				require.NoError(t, err)
				require.NotEqual(t, selfBefore["Config"]["Version"], selfAfter["Config"]["Version"])
				retry.RunWith(&retry.Timer{Timeout: retryTimeout, Wait: retryFrequency}, t, func(r *retry.R) {
					leader, err := Cluster.Leader()
					require.NoError(r, err)
					require.NotEmpty(r, leader)
					members, err := Clients[0].GetClient().Agent().Members(false)
					require.Len(r, members, 5)
				})

			}
		}

		//get the client again as it changed after upgrade.
		client = Clients[0].GetClient()

		// upgrade the leader
		conf := leader.GetConfig()
		selfBefore, err := leader.GetClient().Agent().Self()
		require.NoError(t, err)
		conf.Version = *targetImage
		err = leader.Upgrade(ctx, conf)
		require.NoError(t, err)
		selfAfter, err := leader.GetClient().Agent().Self()
		require.NoError(t, err)
		require.NotEqual(t, selfBefore["Config"]["Version"], selfAfter["Config"]["Version"])
		retry.RunWith(&retry.Timer{Timeout: retryTimeout, Wait: retryFrequency}, t, func(r *retry.R) {
			leader, err := Cluster.Leader()
			require.NoError(r, err)
			require.NotEmpty(r, leader)
			members, err := Clients[0].GetClient().Agent().Members(false)
			require.Len(r, members, 5)
		})

		//Read namespace again
		retry.RunWith(&retry.Timer{Timeout: retryTimeout, Wait: retryFrequency}, t, func(r *retry.R) {
			namespace, _, err := client.Namespaces().Read("default", nil)
			require.NoError(t, err)
			require.NotNil(t, namespace)
			require.Equal(t, "default", namespace.Name)

			namespace, _, err = client.Namespaces().Read("foo-ns", nil)
			require.NoError(t, err)
			require.NotNil(t, namespace)
			require.Equal(t, "foo-ns", namespace.Name)
			require.Equal(t, "foo-ns ns", namespace.Description)
		})
	})

	// Terminate the cluster for the snapshot test
	err = Cluster.Terminate()
	require.NoError(t, err)

	t.Run("Snapshot restore", func(t *testing.T) {

		//Create a cluster from scratch
		Cluster, err := serversCluster(t, numServers, *targetImage)
		require.NoError(t, err)
		numClients := 2
		Clients, err := clientsCreate(numClients, *latestImage)
		client := Clients[0].GetClient()
		err = Cluster.AddNodes(Clients)
		retry.RunWith(&retry.Timer{Timeout: retryTimeout, Wait: retryFrequency}, t, func(r *retry.R) {
			leader, err := Cluster.Leader()
			require.NoError(r, err)
			require.NotEmpty(r, leader)
			members, err := client.Agent().Members(false)
			require.Len(r, members, 5)
		})

		//Restore the saved snapshot
		err = client.Snapshot().Restore(nil, snapshot)
		require.NoError(t, err)

		//make sure we still have the right namespaces
		namespace, _, err := client.Namespaces().Read("default", nil)
		require.NoError(t, err)
		require.NotNil(t, namespace)
		require.Equal(t, "default", namespace.Name)

		namespace, _, err = client.Namespaces().Read("foo-ns", nil)
		require.NoError(t, err)
		require.NotNil(t, namespace)
		require.Equal(t, "foo-ns", namespace.Name)
		require.Equal(t, "foo-ns ns", namespace.Description)
	})
}
