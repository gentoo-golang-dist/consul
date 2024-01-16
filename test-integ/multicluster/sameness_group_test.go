//go:build consulent

package multicluster

import (
	"context"
	"fmt"
	"testing"

	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/test-integ/tenancy"
	"github.com/hashicorp/consul/test-integ/topoutil"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

const (
	ap1Partition = "ap1"
	ap2Partition = "ap2"
)

func TestSamenessGroup(t *testing.T) {
	t.Parallel()

	cfg := newConfig(t)
	sp := sprawltest.Launch(t, cfg)
	cluster := sp.Topology().Clusters["cluster1"]
	client := tenancy.NewClient(sp.ResourceServiceClientForCluster(cluster.Name))

	createPartition(t, client, ap1Partition)
	createPartition(t, client, ap2Partition)

	partitions := []string{ap1Partition, ap2Partition, tenancy.DefaultPartitionName}

	// Create the resources in each partition
	for _, partition := range partitions {
		createResources(t, client, partition, partitions)
	}

	// Assert that ComputedExportedServicesResource is created in each partition
	for _, partition := range partitions {
		assertComputedExportedServicesResource(t, client, partition, partitions)
	}
}

// createResources created the following resource in the given partition
// 1. static-server and static-client services
// 2. Sameness group resource which includes the partitions : default, ap1, ap2
// 3. Exported Services resource which exports the static-server service to the created sameness group
func createResources(t *testing.T, client *tenancy.Client, ap string, partitions []string) {
	// Create services
	staticServer := createService(t, client, "static-server", ap, tenancy.DefaultNamespaceName)
	createService(t, client, "static-client", ap, tenancy.DefaultNamespaceName)

	// Create Sameness group
	sg := &pbmulticluster.SamenessGroup{
		Members: []*pbmulticluster.SamenessGroupMember{
			{
				Member: &pbmulticluster.SamenessGroupMember_Partition{
					Partition: ap,
				},
			},
		}}

	for _, partition := range partitions {
		if partition != ap {
			sg.Members = append(sg.Members, &pbmulticluster.SamenessGroupMember{
				Member: &pbmulticluster.SamenessGroupMember_Partition{
					Partition: partition,
				},
			})
		}
	}

	sgResource := createSamenessGroupResource(t, client, ap, sg)

	// Create exported services resource
	consumers := []*pbmulticluster.ExportedServicesConsumer{
		{
			ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{
				SamenessGroup: sgResource.Id.Name,
			},
		},
	}
	es := &pbmulticluster.ExportedServices{
		Services:  []string{staticServer.Id.Name},
		Consumers: consumers,
	}

	createExportedServicesResource(t, client, ap, es)
}

// assertComputedExportedServicesResource asserts whether the computedExportedServices was created properly
func assertComputedExportedServicesResource(t *testing.T, client *tenancy.Client, ap string, partitions []string) {
	ces := client.WaitForResourceExists(t, &pbresource.ID{
		Name:    "global",
		Type:    pbmulticluster.ComputedExportedServicesType,
		Tenancy: &pbresource.Tenancy{Partition: ap},
	})

	var computedExportedServices pbmulticluster.ComputedExportedServices
	err := ces.Data.UnmarshalTo(&computedExportedServices)
	require.NoError(t, err)

	expectedConsumers := []*pbmulticluster.ComputedExportedServiceConsumer{}

	for _, partition := range partitions {
		if partition != ap {
			expectedConsumers = append(expectedConsumers, &pbmulticluster.ComputedExportedServiceConsumer{
				Tenancy: &pbmulticluster.ComputedExportedServiceConsumer_Partition{
					Partition: partition,
				},
			})
		}
	}

	expectedComputedExportedServices := &pbmulticluster.ComputedExportedServices{
		Services: []*pbmulticluster.ComputedExportedService{
			{
				TargetRef: &pbresource.Reference{
					Type:    pbcatalog.ServiceType,
					Tenancy: &pbresource.Tenancy{Partition: ap, Namespace: tenancy.DefaultNamespaceName, PeerName: tenancy.DefaultPeerName},
					Name:    "static-server",
				},
				Consumers: expectedConsumers,
			},
		},
	}

	require.True(t, proto.Equal(expectedComputedExportedServices, &computedExportedServices))
}

func newConfig(t *testing.T) *topology.Config {
	const clusterName = "cluster1"
	servers := topoutil.NewTopologyServerSet(clusterName+"-server", 3, []string{clusterName}, nil)

	cluster := &topology.Cluster{
		Enterprise:      utils.IsEnterprise(),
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

func createSamenessGroupResource(t *testing.T, resourceServiceClient *tenancy.Client, apName string, samenessGroup *pbmulticluster.SamenessGroup) *pbresource.Resource {
	sg := &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    fmt.Sprintf(`samenessgroup-%s`, apName),
			Type:    pbmulticluster.SamenessGroupType,
			Tenancy: &pbresource.Tenancy{Partition: apName},
		},
	}
	sg = sprawltest.MustSetResourceData(t, sg, samenessGroup)

	return WriteResource(t, resourceServiceClient, sg)
}

func createExportedServicesResource(t *testing.T, resourceServiceClient *tenancy.Client, apName string, exportedServices *pbmulticluster.ExportedServices) *pbresource.Resource {
	es := &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    fmt.Sprintf(`exportedservices-%s`, apName),
			Type:    pbmulticluster.ExportedServicesType,
			Tenancy: &pbresource.Tenancy{Partition: apName},
		},
	}
	es = sprawltest.MustSetResourceData(t, es, exportedServices)

	return WriteResource(t, resourceServiceClient, es)
}

func createPartition(t *testing.T, resourceServiceClient *tenancy.Client, apName string) *pbresource.Resource {
	partition := &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    apName,
			Type:    pbtenancy.PartitionType,
			Tenancy: &pbresource.Tenancy{},
		},
	}

	return WriteResource(t, resourceServiceClient, partition)
}

func createService(t *testing.T, resourceServiceClient *tenancy.Client, svcName string, ap string, ns string) *pbresource.Resource {
	service := &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    svcName,
			Type:    pbcatalog.ServiceType,
			Tenancy: &pbresource.Tenancy{Partition: ap, Namespace: ns},
		},
	}
	service = sprawltest.MustSetResourceData(t, service, &pbcatalog.Service{
		Workloads: &pbcatalog.WorkloadSelector{},
		Ports:     []*pbcatalog.ServicePort{},
	})

	return WriteResource(t, resourceServiceClient, service)
}

func WriteResource(t *testing.T, resourceServiceClient *tenancy.Client, res *pbresource.Resource) *pbresource.Resource {
	rsp, err := resourceServiceClient.Write(context.Background(), &pbresource.WriteRequest{Resource: res})
	require.NoError(t, err)

	return resourceServiceClient.WaitForResourceExists(t, rsp.Resource.Id)
}
