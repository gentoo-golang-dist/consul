//go:build consulent

package tenancy

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/test-integ/topoutil"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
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

	// // 5 partitions
	// // @ 5 namespaces per partition
	// // @ 5 services per namespace
	// // ==============================
	// // ~125 resources total
	partitions := []*pbresource.Resource{}
	tenants := []*pbresource.Resource{}
	numPartitions := 5
	numNamespaces := 5
	numServices := 5

	for i := 0; i < numPartitions; i++ {
		partition := &pbresource.Resource{
			Id: &pbresource.ID{
				Name:    fmt.Sprintf("partition-%d", i),
				Type:    pbtenancy.PartitionType,
				Tenancy: &pbresource.Tenancy{},
			},
		}
		rsp, err := client.Write(context.Background(), &pbresource.WriteRequest{Resource: partition})
		require.NoError(t, err)
		partition = client.WaitForResourceExists(t, rsp.Resource.Id)
		partitions = append(partitions, partition)

		for j := 0; j < numNamespaces; j++ {
			namespace := &pbresource.Resource{
				Id: &pbresource.ID{
					Name:    fmt.Sprintf("namespace-%d", j),
					Type:    pbtenancy.NamespaceType,
					Tenancy: &pbresource.Tenancy{Partition: partition.Id.Name},
				},
			}
			rsp, err := client.Write(context.Background(), &pbresource.WriteRequest{Resource: namespace})
			require.NoError(t, err)
			namespace = client.WaitForResourceExists(t, rsp.Resource.Id)
			tenants = append(tenants, namespace)

			for k := 0; k < numServices; k++ {
				service := &pbresource.Resource{
					Id: &pbresource.ID{
						Name:    fmt.Sprintf("service-%d", k),
						Type:    pbcatalog.ServiceType,
						Tenancy: &pbresource.Tenancy{Partition: partition.Id.Name, Namespace: namespace.Id.Name},
					},
				}
				service = sprawltest.MustSetResourceData(t, service, &pbcatalog.Service{
					Workloads: &pbcatalog.WorkloadSelector{},
					Ports:     []*pbcatalog.ServicePort{},
				})
				rsp, err := client.Write(context.Background(), &pbresource.WriteRequest{Resource: service})
				require.NoError(t, err)
				service = client.WaitForResourceExists(t, rsp.Resource.Id)
				tenants = append(tenants, service)
			}
		}
	}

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

func newConfig(t *testing.T) *topology.Config {
	const clusterName = "cluster1"
	servers := topoutil.NewTopologyServerSet(clusterName+"-server", 3, []string{clusterName}, nil)

	cluster := &topology.Cluster{
		Enterprise:      true,
		Name:            clusterName,
		Nodes:           servers,
		EnableV2:        true,
		EnableV2Tenancy: true,
	}

	return &topology.Config{
		Images:   utils.TargetImages(),
		Networks: []*topology.Network{{Name: clusterName}},
		Clusters: []*topology.Cluster{cluster},
	}
}
