//go:build consulent

package tenancy

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
)

// TestNamespaceLifecycle sets up the following:
//
// - 1 cluster
// - 3 servers in that cluster
// - v2 resources and v2 tenancy are activated
//
// When this test is executed it tests the full lifecycle for a
// small number of namespaces:
// - creation of namespaces in non-default partition
// - populating resources under namespaces
// - finally deleting everything
func TestNamespaceLifecycle(t *testing.T) {
	t.Parallel()

	cfg := newConfig(t)
	sp := sprawltest.Launch(t, cfg)
	cluster := sp.Topology().Clusters["cluster1"]
	client := NewClient(sp.ResourceServiceClientForCluster(cluster.Name))

	// // 1 partition
	// // @ 3 namespaces in the partition
	// // @ 3 services per namespace
	// // ==============================
	// // 10 resources total
	tenants := []*pbresource.Resource{}
	numNamespaces := 3
	numServices := 3

	// Default namespace and partition are expected to exist
	// when we boostrap a cluster
	defaultPartition := client.RequireResourceExists(t, &pbresource.ID{
		Name: DefaultPartitionName,
		Type: pbtenancy.PartitionType,
	})

	client.RequireResourceExists(t, &pbresource.ID{
		Name:    DefaultNamespaceName,
		Type:    pbtenancy.NamespaceType,
		Tenancy: &pbresource.Tenancy{Partition: defaultPartition.Id.Name},
	})

	// Create a non-default partition
	partition := createPartition(t, client, "ap-test")

	// Namespaces are created in the new non-default partition
	namespaces := createNamespaces(t, client, numNamespaces, partition.Id.Name)

	for _, namespace := range namespaces {
		services := createServices(t, client, numServices, partition.Id.Name, namespace.Id.Name)
		tenants = append(tenants, services...)
	}

	// Verify test setup
	require.Equal(t, len(tenants), 9)

	// List namespaces
	listRsp, err := client.List(client.Context(t), &pbresource.ListRequest{
		Type:       pbtenancy.NamespaceType,
		Tenancy:    &pbresource.Tenancy{Partition: partition.Id.Name},
		NamePrefix: "namespace-",
	})
	require.NoError(t, err)
	require.Equal(t, len(namespaces), len(listRsp.Resources))

	// Delete all namespaces
	for _, namespace := range namespaces {
		_, err := client.Delete(client.Context(t), &pbresource.DeleteRequest{Id: namespace.Id})
		require.NoError(t, err)
		client.WaitForDeletion(t, namespace.Id)
	}

	// Make sure no namespace tenants left behind
	for _, tenant := range tenants {
		client.RequireResourceNotFound(t, tenant.Id)
	}

	// Test clean up partition created
	_, err = client.Delete(client.Context(t), &pbresource.DeleteRequest{Id: partition.Id})
	require.NoError(t, err)
	client.WaitForDeletion(t, partition.Id)
	client.RequireResourceNotFound(t, partition.Id)
}
