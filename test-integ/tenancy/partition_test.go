//go:build consulent

package tenancy

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
)

// TestPartitionLifecycle sets up the following:
//
// - 1 cluster
// - 3 servers in that cluster
// - v2 resources and v2 tenancy are activated
//
// When this test is executed it tests the full lifecycle for a
// small number of partitions from creation, populating with
// namspaces and resources, and finally deleting everything.
func TestPartitionLifecycle(t *testing.T) {
	t.Parallel()

	cfg := newConfig(t)
	sp := sprawltest.Launch(t, cfg)
	cluster := sp.Topology().Clusters["cluster1"]
	client := NewClient(sp.ResourceServiceClientForCluster(cluster.Name))

	// 5 partitions
	// @ 5 namespaces per partition
	// @ 5 services per namespace
	// ==============================
	// 155 resources total
	partitions := []*pbresource.Resource{}
	tenants := []*pbresource.Resource{}
	numPartitions := 5
	numNamespaces := 5
	numServices := 5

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

	for i := 0; i < numPartitions; i++ {
		partition := createPartition(t, client, fmt.Sprintf("partition-%d", i))
		partitions = append(partitions, partition)

		namespaces := createNamespaces(t, client, numNamespaces, partition.Id.Name)
		tenants = append(tenants, namespaces...)

		for _, namespace := range namespaces {
			services := createServices(t, client, numServices, partition.Id.Name, namespace.Id.Name)
			tenants = append(tenants, services...)
		}
	}

	// Verify test setup
	totalNamespaces := numPartitions * numNamespaces
	totalServices := totalNamespaces * numServices
	totalTenants := totalNamespaces + totalServices

	require.Equal(t, len(tenants), totalTenants)

	// List partitions
	listRsp, err := client.List(client.Context(t), &pbresource.ListRequest{
		Type:       pbtenancy.PartitionType,
		Tenancy:    &pbresource.Tenancy{},
		NamePrefix: "partition-",
	})
	require.NoError(t, err)
	require.Equal(t, len(partitions), len(listRsp.Resources))

	// Delete everything
	for _, partition := range partitions {
		_, err := client.Delete(client.Context(t), &pbresource.DeleteRequest{Id: partition.Id})
		require.NoError(t, err)
		client.WaitForDeletion(t, partition.Id)
	}

	// Make sure no tenants left behind
	for _, tenant := range tenants {
		client.RequireResourceNotFound(t, tenant.Id)
	}
}

func createPartition(t *testing.T, resourceServiceClient *Client, apName string) *pbresource.Resource {
	partition := &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    apName,
			Type:    pbtenancy.PartitionType,
			Tenancy: &pbresource.Tenancy{},
		},
	}
	rsp, err := resourceServiceClient.Write(context.Background(), &pbresource.WriteRequest{Resource: partition})
	require.NoError(t, err)
	partition = resourceServiceClient.WaitForResourceExists(t, rsp.Resource.Id)

	return partition
}
