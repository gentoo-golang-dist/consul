//go:build consulent

package multicluster

import (
	"fmt"
	"strings"
	"testing"

	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2"
	pbmulticlusterv2beta1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/test-integ/tenancy"
	"github.com/hashicorp/consul/test-integ/topoutil"
	libassert "github.com/hashicorp/consul/test/integration/consul-container/libs/assert"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/hashicorp/consul/testing/deployer/sprawl/sprawltest"
	"github.com/hashicorp/consul/testing/deployer/topology"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// TestSamenessGroup sets up the following:
//
// - 1 cluster (no peering / no wanfed)
// - 3 servers in that cluster
// - v2 arch is activated
// - for each tenancy, only using v2 constructs:
//   - a static-server
//   - a static-client with one explicit destination to a single port service
//   - a sameness group having all the partitions
//   - a exported services resource which uses sameness group
//   - a traffic permissions controller which uses the sameness group
//
// Assertions:
//   - ComputedExportedServices is asserted whether the sameness group is expanded to consumers
//   - The sprawltest relationsips are asserted to ensure that samness group works with traffic permissions
func TestSamenessGroup(t *testing.T) {
	t.Parallel()

	tenancies := []*pbresource.Tenancy{
		{
			Partition: "ap1",
			Namespace: "default",
		},
		{
			Partition: "ap2",
			Namespace: "default",
		},
		{
			Partition: "default",
			Namespace: "default",
		},
	}

	cfg := testSamenessGroupCreator{
		tenancies: tenancies,
	}.NewConfig(t)

	sp := sprawltest.Launch(t, cfg)
	cluster := sp.Topology().Clusters["cluster1"]
	client := tenancy.NewClient(sp.ResourceServiceClientForCluster(cluster.Name))

	// Assert that ComputedExportedServicesResource is created in each partition
	for _, tenancy := range tenancies {
		assertComputedExportedServicesResource(t, client, tenancy, tenancies)
	}

	ships := sp.Topology().ComputeRelationships()
	asserter := topoutil.NewAsserter(sp)
	t.Log(topology.RenderRelationships(ships))

	// Make sure things are in v2.
	for _, tenancy := range tenancies {
		for _, name := range []string{
			"static-server",
			"static-client",
		} {
			libassert.CatalogV2ServiceHasEndpointCount(t, client, name, tenancy, 1)
		}
	}

	// Check relationships
	for _, ship := range ships {
		t.Run("relationship: "+ship.String(), func(t *testing.T) {
			var (
				wrk  = ship.Caller
				dest = ship.Destination
			)

			clusterPrefix := clusterPrefix(dest.PortName, dest.ID, dest.Cluster)
			asserter.DestinationEndpointStatus(t, wrk, clusterPrefix+".", "HEALTHY", 1)
			if dest.LocalPort > 0 {
				asserter.HTTPServiceEchoes(t, wrk, dest.LocalPort, "")
			}
			asserter.FortioFetch2FortioName(t, wrk, dest, cluster.Name, dest.ID)
		})
	}
}

type testSamenessGroupCreator struct {
	tenancies []*pbresource.Tenancy
}

func (c testSamenessGroupCreator) NewConfig(t *testing.T) *topology.Config {
	const clusterName = "cluster1"
	servers := topoutil.NewTopologyServerSet(clusterName+"-server", 3, []string{clusterName}, nil)

	cluster := &topology.Cluster{
		Enterprise: utils.IsEnterprise(),
		Name:       clusterName,
		Nodes:      servers,
		EnableV2:   true,
	}

	lastNode := 0
	nodeName := func() string {
		lastNode++
		return fmt.Sprintf("%s-box%d", clusterName, lastNode)
	}

	for i := range c.tenancies {
		c.topologyConfigAddNodes(t, cluster, nodeName, c.tenancies[i])
		c.topologyConfigAddInitialResources(t, cluster, c.tenancies[i])
	}

	return &topology.Config{
		Images:   utils.TargetImages(),
		Networks: []*topology.Network{{Name: clusterName}},
		Clusters: []*topology.Cluster{cluster},
	}
}

func (c testSamenessGroupCreator) topologyConfigAddNodes(
	t *testing.T,
	cluster *topology.Cluster,
	nodeName func() string,
	tenancy *pbresource.Tenancy,
) {
	clusterName := cluster.Name
	newID := func(name string, tenancy *pbresource.Tenancy) topology.ID {
		return topology.ID{
			Partition: tenancy.Partition,
			Namespace: tenancy.Namespace,
			Name:      name,
		}
	}

	serverNode := &topology.Node{
		Kind:      topology.NodeKindDataplane,
		Version:   topology.NodeVersionV2,
		Partition: tenancy.Partition,
		Name:      nodeName(),
		Workloads: []*topology.Workload{
			topoutil.NewFortioWorkloadWithDefaults(
				clusterName,
				newID("static-server", tenancy),
				topology.NodeVersionV2,
				nil,
			),
		},
	}

	var destination []*topology.Destination
	for i, ten := range c.tenancies {
		destination = append(destination, &topology.Destination{
			ID:           newID("static-server", ten),
			PortName:     "http",
			LocalAddress: "0.0.0.0", // needed for an assertion
			LocalPort:    5000 + i,
		})
	}

	clientNode := &topology.Node{
		Kind:      topology.NodeKindDataplane,
		Version:   topology.NodeVersionV2,
		Partition: tenancy.Partition,
		Name:      nodeName(),
		Workloads: []*topology.Workload{
			topoutil.NewFortioWorkloadWithDefaults(
				clusterName,
				newID("static-client", tenancy),
				topology.NodeVersionV2,
				func(wrk *topology.Workload) {
					wrk.Destinations = destination
				},
			),
		},
	}

	cluster.Nodes = append(cluster.Nodes,
		clientNode,
		serverNode,
	)
}

func (c testSamenessGroupCreator) topologyConfigAddInitialResources(
	t *testing.T,
	cluster *topology.Cluster,
	tenancy *pbresource.Tenancy,
) {
	// Add sameness group
	members := []*pbmulticlusterv2beta1.SamenessGroupMember{
		{
			Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
				Partition: tenancy.Partition,
			},
		},
	}
	for _, ten := range c.tenancies {
		if ten.Partition != tenancy.Partition {
			members = append(members, &pbmulticlusterv2beta1.SamenessGroupMember{
				Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
					Partition: ten.Partition,
				},
			})
		}
	}

	samenessGroup := sprawltest.MustSetResourceData(t, &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    "samenessgroup",
			Type:    pbmulticlusterv2beta1.SamenessGroupType,
			Tenancy: &pbresource.Tenancy{Partition: tenancy.Partition},
		},
	}, &pbmulticlusterv2beta1.SamenessGroup{
		Members: members,
	})

	// Add exported services resource
	consumers := []*pbmulticluster.ExportedServicesConsumer{
		{
			ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{
				SamenessGroup: "samenessgroup",
			},
		},
	}
	exportedServices := sprawltest.MustSetResourceData(t, &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    "exportedservices",
			Type:    pbmulticluster.ExportedServicesType,
			Tenancy: &pbresource.Tenancy{Partition: tenancy.Partition},
		},
	}, &pbmulticluster.ExportedServices{
		Services:  []string{"static-server"},
		Consumers: consumers,
	})

	// Add traffic permissions
	sources := []*pbauth.Source{
		{
			IdentityName:  "static-client",
			SamenessGroup: samenessGroup.Id.Name,
		},
	}

	trafficPerms := sprawltest.MustSetResourceData(t, &pbresource.Resource{
		Id: &pbresource.ID{
			Type:    pbauth.TrafficPermissionsType,
			Name:    "static-server-perms",
			Tenancy: tenancy,
		},
	}, &pbauth.TrafficPermissions{
		Destination: &pbauth.Destination{
			IdentityName: "static-server",
		},
		Action: pbauth.Action_ACTION_ALLOW,
		Permissions: []*pbauth.Permission{{
			Sources: sources,
		}},
	})

	cluster.InitialResources = append(cluster.InitialResources,
		samenessGroup,
		exportedServices,
		trafficPerms,
	)
}

// assertComputedExportedServicesResource asserts whether the computedExportedServices has the
// sameness group expanded to consumers
func assertComputedExportedServicesResource(t *testing.T, client *tenancy.Client, tenancy *pbresource.Tenancy, tenancies []*pbresource.Tenancy) {

	expectedConsumers := []*pbmulticluster.ComputedExportedServiceConsumer{}
	for _, ten := range tenancies {
		if ten.Partition != tenancy.Partition {
			expectedConsumers = append(expectedConsumers, &pbmulticluster.ComputedExportedServiceConsumer{
				Tenancy: &pbmulticluster.ComputedExportedServiceConsumer_Partition{
					Partition: ten.Partition,
				},
			})
		}
	}

	expectedComputedExportedServices := &pbmulticluster.ComputedExportedServices{
		Services: []*pbmulticluster.ComputedExportedService{
			{
				TargetRef: &pbresource.Reference{
					Type:    pbcatalog.ServiceType,
					Tenancy: &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "default"},
					Name:    "static-server",
				},
				Consumers: expectedConsumers,
			},
		},
	}

	var computedExportedServices pbmulticluster.ComputedExportedServices
	ces := client.WaitForResourceExists(t, &pbresource.ID{
		Name:    "global",
		Type:    pbmulticluster.ComputedExportedServicesType,
		Tenancy: &pbresource.Tenancy{Partition: tenancy.Partition},
	})
	err := ces.Data.UnmarshalTo(&computedExportedServices)
	require.NoError(t, err)

	require.True(t, proto.Equal(expectedComputedExportedServices, &computedExportedServices))
}

func clusterPrefix(port string, svcID topology.ID, cluster string) string {
	if svcID.PartitionOrDefault() == "default" {
		return strings.Join([]string{port, svcID.Name, svcID.Namespace, cluster, "internal"}, ".")
	} else {
		return strings.Join([]string{port, svcID.Name, svcID.Namespace, svcID.Partition, cluster, "internal-v1"}, ".")
	}
}
