//go:build consulent

// This file tests the behaviour of the controller
// when handling sameness groups.

package exportedservices

import (
	"github.com/hashicorp/consul/internal/controller"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2"
	pbmulticlusterv2beta1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/proto/private/prototest"
	"github.com/stretchr/testify/require"
)

func (suite *controllerSuite) TestReconcile_ComputeCES_WithSamenessGroupReference() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		suite.writeService("svc-0", tenancy)
		suite.writeService("svc-1", tenancy)
		suite.writeService("svc-2", tenancy)

		samenessGroupData := &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "part-3",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		samenessGrpRes1 := suite.writeSamenessGroup("sg-1", tenancy, samenessGroupData)

		// Export the svc-0 service to just peers
		exportedSvcData := &pbmulticluster.ExportedServices{
			Services: []string{"svc-0"},
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-1"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-2"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-1"}},
			},
		}
		suite.writeExportedService("exp-svc-0", tenancy, exportedSvcData)

		samenessGroupData = &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-n",
					},
				},
			},
		}
		samenessGrpRes2 := suite.writeSamenessGroup("sg-2", tenancy, samenessGroupData)

		nesData := &pbmulticluster.NamespaceExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-2"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{Partition: "part-1"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-2"}},
			},
		}
		suite.writeNamespaceExportedService("nes", tenancy, nesData)

		samenessGroupData = &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-m",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "part-m",
					},
				},
			},
		}
		samenessGrpRes3 := suite.writeSamenessGroup("sg-3", tenancy, samenessGroupData)

		// Export all services in a given partition to `part-n` partition
		pesData := &pbmulticluster.PartitionExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{Partition: "part-n"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-3"}},
			},
		}
		suite.writePartitionedExportedService("pes", tenancy, pesData)

		id := rtest.Resource(pbmulticluster.ComputedExportedServicesType, "global").WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).ID()
		require.NotNil(suite.T(), id)

		err := suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		res := suite.client.RequireResourceExists(suite.T(), id)
		computedCES := suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())

		expectedCES := &pbmulticluster.ComputedExportedServices{
			Services: []*pbmulticluster.ComputedExportedService{
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-0",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-1", "peer"),
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("peer-m", "peer"),
						suite.constructConsumer("peer-n", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-3", "partition"),
						suite.constructConsumer("part-m", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-1",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("peer-m", "peer"),
						suite.constructConsumer("peer-n", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-m", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-2",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("peer-m", "peer"),
						suite.constructConsumer("peer-n", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-m", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
			},
		}

		prototest.AssertDeepEqual(suite.T(), expectedCES, computedCES)

		suite.client.MustDelete(suite.T(), samenessGrpRes1.Id)
		suite.client.MustDelete(suite.T(), samenessGrpRes2.Id)
		suite.client.MustDelete(suite.T(), samenessGrpRes3.Id)
	})
}

func (suite *controllerSuite) TestReconcile_ComputeCES_WithMissingSamenessGroupReferences() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		suite.writeService("svc-0", tenancy)
		suite.writeService("svc-1", tenancy)
		suite.writeService("svc-2", tenancy)

		samenessGroupData := &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "part-3",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		samenessGrpRes1 := suite.writeSamenessGroup("sg-1", tenancy, samenessGroupData)

		// Export the svc-0 service to just peers
		exportedSvcData := &pbmulticluster.ExportedServices{
			Services: []string{"svc-0"},
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-1"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-2"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-1"}},
			},
		}
		expSvc := suite.writeExportedService("exp-svc-0", tenancy, exportedSvcData)

		samenessGroupData = &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-n",
					},
				},
			},
		}
		samenessGrpRes2 := suite.writeSamenessGroup("sg-2", tenancy, samenessGroupData)

		nesData := &pbmulticluster.NamespaceExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-2"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{Partition: "part-1"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-2"}},
			},
		}
		nes := suite.writeNamespaceExportedService("nes", tenancy, nesData)

		samenessGroupData = &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-m",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "part-m",
					},
				},
			},
		}
		samenessGrpRes3 := suite.writeSamenessGroup("sg-3", tenancy, samenessGroupData)

		// Export all services in a given partition to `part-n` partition
		pesData := &pbmulticluster.PartitionExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{Partition: "part-n"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-3"}},
			},
		}
		pes := suite.writePartitionedExportedService("pes", tenancy, pesData)

		id := rtest.Resource(pbmulticluster.ComputedExportedServicesType, "global").WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).ID()
		require.NotNil(suite.T(), id)

		err := suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		res := suite.client.RequireResourceExists(suite.T(), id)
		computedCES := suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())

		expectedCES := &pbmulticluster.ComputedExportedServices{
			Services: []*pbmulticluster.ComputedExportedService{
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-0",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-1", "peer"),
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("peer-m", "peer"),
						suite.constructConsumer("peer-n", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-3", "partition"),
						suite.constructConsumer("part-m", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-1",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("peer-m", "peer"),
						suite.constructConsumer("peer-n", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-m", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-2",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("peer-m", "peer"),
						suite.constructConsumer("peer-n", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-m", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
			},
		}

		prototest.AssertDeepEqual(suite.T(), expectedCES, computedCES)

		// Delete all the sameness groups
		suite.client.MustDelete(suite.T(), samenessGrpRes1.Id)
		suite.client.MustDelete(suite.T(), samenessGrpRes2.Id)
		suite.client.MustDelete(suite.T(), samenessGrpRes3.Id)

		err = suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		res = suite.client.RequireResourceExists(suite.T(), id)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1", "sg-2", "sg-3"})))

		expectedCES = &pbmulticluster.ComputedExportedServices{
			Services: []*pbmulticluster.ComputedExportedService{
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-0",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-1", "peer"),
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-1",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-2",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
			},
		}

		prototest.AssertDeepEqual(suite.T(), expectedCES, computedCES)

		// Check if the ExportedService, NamespaceExportedService and
		// ParititionExportedService resources have a failed compute condition
		// because of missing sameness groups
		expSvc = suite.client.RequireResourceExists(suite.T(), expSvc.Id)
		rtest.RequireStatusCondition(suite.T(), expSvc, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1"})))

		nes = suite.client.RequireResourceExists(suite.T(), nes.Id)
		rtest.RequireStatusCondition(suite.T(), nes, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-2"})))

		pes = suite.client.RequireResourceExists(suite.T(), pes.Id)
		rtest.RequireStatusCondition(suite.T(), pes, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-3"})))

		suite.client.MustDelete(suite.T(), expSvc.Id)
		suite.client.MustDelete(suite.T(), nes.Id)
		suite.client.MustDelete(suite.T(), pes.Id)
	})
}

// This test tests the behaviour where deletion of a referenced
// sameness group has no impact on the final data present in
// the CES. We just make sure to verify if the missing sameness
// group error is reflected in the resource's status.
func (suite *controllerSuite) TestReconcile_ComputeCES_WithMissingSamenessGroupReferences_WithNoChangeToCES() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		suite.writeService("svc-0", tenancy)
		suite.writeService("svc-1", tenancy)
		suite.writeService("svc-2", tenancy)

		samenessGroupData := &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-1",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		samenessGrpRes1 := suite.writeSamenessGroup("sg-1", tenancy, samenessGroupData)

		// Export the svc-0 service to just peers
		exportedSvcData := &pbmulticluster.ExportedServices{
			Services: []string{"svc-0"},
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-1"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-2"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-1"}},
			},
		}
		expSvc := suite.writeExportedService("exp-svc-0", tenancy, exportedSvcData)

		samenessGroupData = &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-2",
					},
				},
			},
		}
		samenessGrpRes2 := suite.writeSamenessGroup("sg-2", tenancy, samenessGroupData)

		nesData := &pbmulticluster.NamespaceExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{Peer: "peer-2"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{Partition: "part-1"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-2"}},
			},
		}
		nes := suite.writeNamespaceExportedService("nes", tenancy, nesData)

		samenessGroupData = &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "part-n",
					},
				},
			},
		}
		samenessGrpRes3 := suite.writeSamenessGroup("sg-3", tenancy, samenessGroupData)

		// Export all services in a given partition to `part-n` partition
		pesData := &pbmulticluster.PartitionExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{Partition: "part-n"}},
				{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{SamenessGroup: "sg-3"}},
			},
		}
		pes := suite.writePartitionedExportedService("pes", tenancy, pesData)

		id := rtest.Resource(pbmulticluster.ComputedExportedServicesType, "global").WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).ID()
		require.NotNil(suite.T(), id)

		err := suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		res := suite.client.RequireResourceExists(suite.T(), id)
		computedCES := suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())

		expectedCES := &pbmulticluster.ComputedExportedServices{
			Services: []*pbmulticluster.ComputedExportedService{
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-0",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-1", "peer"),
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-1",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
				{
					TargetRef: &pbresource.Reference{
						Type:    pbcatalog.ServiceType,
						Tenancy: tenancy,
						Name:    "svc-2",
					},
					Consumers: []*pbmulticluster.ComputedExportedServiceConsumer{
						suite.constructConsumer("peer-2", "peer"),
						suite.constructConsumer("part-1", "partition"),
						suite.constructConsumer("part-n", "partition"),
					},
				},
			},
		}

		prototest.AssertDeepEqual(suite.T(), expectedCES, computedCES)

		// Delete all the sameness groups
		suite.client.MustDelete(suite.T(), samenessGrpRes1.Id)
		suite.client.MustDelete(suite.T(), samenessGrpRes2.Id)
		suite.client.MustDelete(suite.T(), samenessGrpRes3.Id)

		passThroughClient := newPassThroughResourceClient(suite.client)
		rt := suite.controllerRuntimeWithPassThroughClient(passThroughClient)

		err = suite.reconciler.Reconcile(suite.ctx, rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		res = suite.client.RequireResourceExists(suite.T(), id)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1", "sg-2", "sg-3"})))
		require.Equal(suite.T(), 0, passThroughClient.writesCount)
		require.Equal(suite.T(), 4, passThroughClient.writeStatusCount)

		// Check if the ExportedService, NamespaceExportedService and
		// ParititionExportedService resources have a failed compute condition
		// because of missing sameness groups
		expSvc = suite.client.RequireResourceExists(suite.T(), expSvc.Id)
		rtest.RequireStatusCondition(suite.T(), expSvc, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1"})))

		nes = suite.client.RequireResourceExists(suite.T(), nes.Id)
		rtest.RequireStatusCondition(suite.T(), nes, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-2"})))

		pes = suite.client.RequireResourceExists(suite.T(), pes.Id)
		rtest.RequireStatusCondition(suite.T(), pes, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-3"})))

		suite.client.MustDelete(suite.T(), expSvc.Id)
		suite.client.MustDelete(suite.T(), nes.Id)
		suite.client.MustDelete(suite.T(), pes.Id)
	})
}

func (suite *controllerSuite) TestControllerWithSamenessGroups() {
	// Run the controller manager
	passThroughClient := newPassThroughResourceClient(suite.client)
	rt := suite.controllerRuntimeWithPassThroughClient(passThroughClient)

	mgr := controller.NewManager(passThroughClient, rt.Logger)
	mgr.Register(Controller(suite.samenessGroupExpander))
	mgr.SetRaftLeader(true)
	go mgr.Run(suite.ctx)

	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		id := rtest.Resource(pbmulticluster.ComputedExportedServicesType, "global").WithTenancy(&pbresource.Tenancy{
			Partition: tenancy.Partition,
		}).ID()
		require.NotNil(suite.T(), id)

		svc1 := suite.writeService("svc1", tenancy)
		exportedSvcData := &pbmulticluster.ExportedServices{
			Services: []string{"svc1", "svcx"},
			Consumers: []*pbmulticluster.ExportedServicesConsumer{
				{
					ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{
						Peer: "peer-0",
					},
				},
				{
					ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{
						Partition: "part-0",
					},
				},
			},
		}

		expSvc := suite.writeExportedService("expsvc", tenancy, exportedSvcData)
		require.NotNil(suite.T(), expSvc)

		res := suite.client.WaitForResourceExists(suite.T(), id)
		computedCES := suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())

		expectedComputedExportedService := constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("part-0", "partition"),
				}),
		)

		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		svc2 := suite.writeService("svc2", tenancy)
		svc0 := suite.writeService("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"})

		exportedNamespaceSvcData := &pbmulticluster.NamespaceExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{
				Peer: "peer-1",
			}}},
		}
		namespaceExportedSvc := suite.writeNamespaceExportedService("namesvc", tenancy, exportedNamespaceSvcData)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
		)

		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		svc3 := suite.writeService("svc3", tenancy)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc3", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
		)

		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		suite.client.MustDelete(suite.T(), svc3.Id)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
		)

		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		partitionedExportedSvcData := &pbmulticluster.PartitionExportedServices{
			Consumers: []*pbmulticluster.ExportedServicesConsumer{{ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{
				Peer: "peer-1",
			}}, {ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{
				Peer: "peer-2",
			}}},
		}
		partExpService := suite.writePartitionedExportedService("partsvc", tenancy, partitionedExportedSvcData)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		svc4 := suite.writeService("svc4", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"})

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc4", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		samenessGroupData := &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-x",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "part-y",
					},
				},
			},
		}
		samenessGrpRes := suite.writeSamenessGroup("sg-1", tenancy, samenessGroupData)

		res = suite.client.RequireVersionUnchanged(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())

		// We reuse the same expectedComputedService object since the sameness group
		// created is not referenced anywhere yet.
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		// Edit the exported service config to include the
		// sameness group reference.
		exportedSvcData.Consumers = append(exportedSvcData.Consumers, &pbmulticluster.ExportedServicesConsumer{
			ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{
				SamenessGroup: "sg-1",
			},
		})
		expSvc = suite.writeExportedService(expSvc.Id.Name, tenancy, exportedSvcData)
		require.NotNil(suite.T(), expSvc)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)

		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc4", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
					suite.constructConsumer("peer-x", "peer"),
					suite.constructConsumer("part-0", "partition"),
					suite.constructConsumer("part-y", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
		)

		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		suite.client.MustDelete(suite.T(), svc4.Id)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
					suite.constructConsumer("peer-x", "peer"),
					suite.constructConsumer("part-0", "partition"),
					suite.constructConsumer("part-y", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
		)

		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		// Modify sameness group resource to add a new partition
		// as a member
		samenessGroupData.Members = append(samenessGroupData.Members, &pbmulticlusterv2beta1.SamenessGroupMember{
			Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
				Partition: "part-z",
			},
		})
		samenessGrpRes = suite.writeSamenessGroup(samenessGrpRes.Id.Name, tenancy, samenessGroupData)
		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)

		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
					suite.constructConsumer("peer-x", "peer"),
					suite.constructConsumer("part-0", "partition"),
					suite.constructConsumer("part-y", "partition"),
					suite.constructConsumer("part-z", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		// Delete the sameness group resource
		suite.client.MustDelete(suite.T(), samenessGrpRes.Id)
		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1"})))
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		expSvc = suite.client.RequireResourceExists(suite.T(), expSvc.Id)
		rtest.RequireStatusCondition(suite.T(), expSvc, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1"})))

		suite.writeService("svc5", tenancy)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1"})))
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc5", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("peer-2", "peer"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		expSvc = suite.client.RequireResourceExists(suite.T(), expSvc.Id)
		rtest.RequireStatusCondition(suite.T(), expSvc, statusKey, conditionMissingSamenessGroups(getSamenessGroupsUnresolvedErrorMsg([]string{"sg-1"})))

		// Modify the exported services resource to remove
		// the sameness group consumer.

		consumersWithoutSGs := make([]*pbmulticluster.ExportedServicesConsumer, 0)
		for _, c := range exportedSvcData.Consumers {
			switch c.ConsumerTenancy.(type) {
			case *pbmulticluster.ExportedServicesConsumer_Partition, *pbmulticluster.ExportedServicesConsumer_Peer:
				consumersWithoutSGs = append(consumersWithoutSGs, c)
			default:
				continue
			}
		}
		exportedSvcData.Consumers = consumersWithoutSGs

		// Reset the counters for passThroughClient to discard all the writes
		// that happened till now.
		passThroughClient.resetCounters()

		expSvc = suite.writeExportedService(expSvc.Id.Name, tenancy, exportedSvcData)
		require.NotNil(suite.T(), expSvc)

		// Wait for the status of CES to be updated.
		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		require.Equal(suite.T(), 0, passThroughClient.writesCount)

		suite.client.MustDelete(suite.T(), partExpService.Id)

		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("peer-1", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc2", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc5", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		suite.client.MustDelete(suite.T(), namespaceExportedSvc.Id)
		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		suite.client.MustDelete(suite.T(), expSvc.Id)
		suite.client.WaitForDeletion(suite.T(), res.Id)

		namespaceExportedSvc = suite.writeNamespaceExportedService("namesvc1", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}, exportedNamespaceSvcData)

		res = suite.client.WaitForResourceExists(suite.T(), id)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		expSvc = suite.writeExportedService("expsvc1", tenancy, exportedSvcData)
		res = suite.client.WaitForNewVersion(suite.T(), id, res.Version)
		computedCES = suite.getComputedExportedSvcData(res)
		rtest.RequireStatusCondition(suite.T(), res, statusKey, conditionComputed())
		expectedComputedExportedService = constructComputedExportedServices(
			constructComputedExportedService(
				constructSvcReference("svc0", &pbresource.Tenancy{Partition: tenancy.Partition, Namespace: "app"}),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-1", "peer"),
				},
			),
			constructComputedExportedService(
				constructSvcReference("svc1", tenancy),
				[]*pbmulticluster.ComputedExportedServiceConsumer{
					suite.constructConsumer("peer-0", "peer"),
					suite.constructConsumer("part-0", "partition"),
				},
			),
		)
		prototest.AssertDeepEqual(suite.T(), expectedComputedExportedService, computedCES)

		suite.client.MustDelete(suite.T(), svc0.Id)
		suite.client.MustDelete(suite.T(), svc1.Id)
		suite.client.WaitForDeletion(suite.T(), res.Id)

		// Delete other resources
		suite.client.MustDelete(suite.T(), svc2.Id)
		suite.client.MustDelete(suite.T(), svc3.Id)
		suite.client.MustDelete(suite.T(), expSvc.Id)
		suite.client.MustDelete(suite.T(), namespaceExportedSvc.Id)
		suite.client.MustDelete(suite.T(), partExpService.Id)
	})
}

func (suite *controllerSuite) writeSamenessGroup(name string, tenancy *pbresource.Tenancy, data *pbmulticlusterv2beta1.SamenessGroup) *pbresource.Resource {
	return rtest.Resource(pbmulticlusterv2beta1.SamenessGroupType, name).
		WithData(suite.T(), data).
		WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
		Write(suite.T(), suite.client)
}
