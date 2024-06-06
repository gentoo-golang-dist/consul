//go:build consulent

package trafficpermissions

import (
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/resource/resourcetest"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/proto/private/prototest"
	"github.com/hashicorp/consul/sdk/testutil"
)

func (suite *controllerSuite) TestReconcile_CTPCreate_ReferencingTrafficPermissionsExist_WithSamenessGroups() {
	ctrl := Controller(suite.mapper, suite.sgExpander)
	mgr := controller.NewManager(suite.client, testutil.Logger(suite.T()))
	mgr.Register(ctrl)
	mgr.SetRaftLeader(true)
	go mgr.Run(suite.ctx)

	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {

		// create dead-end traffic permissions
		p1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Peer:      "test",
					Partition: tenancy.Partition,
				},
				{
					SamenessGroup: "sg1",
					Partition:     tenancy.Partition,
				},
			},
		}
		modifiedP1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: tenancy.Partition,
					Peer:      "test",
				},
				{
					Partition: tenancy.Partition,
					// TODO(peering/v2) revisit peer name
					// Peer: tenancy.PeerName,
					Peer: resource.DefaultPeerName,
				},
				{
					Partition: "partition1",
					// TODO(peering/v2) revisit this peer setting
					Peer: resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      "peer1",
				},
			},
		}
		samenessGroupData := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: "partition1",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer1",
					},
				},
			},
		}
		samenessGrpRes1 := resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg1").
			WithData(suite.T(), samenessGroupData).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		tp1 := rtest.Resource(pbauth.TrafficPermissionsType, "tp1").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{p1},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		wi1ID := &pbresource.ID{
			Name:    "wi1",
			Type:    pbauth.ComputedTrafficPermissionsType,
			Tenancy: tp1.Id.Tenancy,
		}
		suite.requireTrafficPermissionsTracking(tp1, wi1ID)
		p2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: "test",
					Peer:      resource.DefaultPeerName,
				},
				{
					SamenessGroup: "sg2",
				},
			},
		}
		modifiedP2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: "test",
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: "partition2",
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      "peer2",
				},
			},
		}

		samenessGroup2Data := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: "partition2",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer2",
					},
				},
			},
		}
		samenessGrpRes2 := resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg2").
			WithData(suite.T(), samenessGroup2Data).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		tp2 := rtest.Resource(pbauth.TrafficPermissionsType, "tp2").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{p2},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp2, wi1ID)

		// create the workload identity that they reference
		wi := rtest.Resource(pbauth.WorkloadIdentityType, "wi1").WithTenancy(tenancy).Write(suite.T(), suite.client)
		id := rtest.Resource(pbauth.ComputedTrafficPermissionsType, wi.Id.Name).WithTenancy(tenancy).WithOwner(wi.Id).ID()

		ctp := suite.client.WaitForReconciliation(suite.T(), resource.ReplaceType(pbauth.ComputedTrafficPermissionsType, id), StatusKey)
		// Ensure that the CTP was created
		suite.requireCTP(ctp, []*pbauth.Permission{modifiedP2}, []*pbauth.Permission{modifiedP1})
		rtest.RequireOwner(suite.T(), ctp, wi.Id, true)

		// update sameness groups
		samenessGroupData1New := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: "partition3",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer3",
					},
				},
			},
		}
		samenessGroupData2New := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: "partition4",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer4",
					},
				},
			},
		}

		resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg1").
			WithData(suite.T(), samenessGroupData1New).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg2").
			WithData(suite.T(), samenessGroupData2New).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		modifiedP1 = &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: tenancy.Partition,
					Peer:      "test",
				},
				{
					Partition: tenancy.Partition,
					// TODO(peering/v2) revisit peer name
					// Peer:      tenancy.PeerName,
					Peer: resource.DefaultPeerName,
				},
				{
					Partition: "partition3",
					// TODO(peering/v2) revisit peer name
					// Peer:      tenancy.PeerName,
					Peer: resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      "peer3",
				},
			},
		}

		modifiedP2 = &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: "test",
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: "partition4",
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      "peer4",
				},
			},
		}

		ctp = suite.client.WaitForReconciliation(suite.T(), resource.ReplaceType(pbauth.ComputedTrafficPermissionsType, id), StatusKey)
		ctp = suite.client.WaitForNewVersion(suite.T(), id, ctp.Version)
		// Ensure that the CTP was created
		suite.requireCTP(ctp, []*pbauth.Permission{modifiedP2}, []*pbauth.Permission{modifiedP1})
		rtest.RequireStatusCondition(suite.T(), ctp, StatusKey, ConditionComputed("wi1", false))

		// delete sameness groups
		// delete sameness group sg1
		suite.client.MustDelete(suite.T(), samenessGrpRes1.Id)

		ctp = suite.client.WaitForReconciliation(suite.T(), resource.ReplaceType(pbauth.ComputedTrafficPermissionsType, id), StatusKey)
		ctp = suite.client.WaitForNewVersion(suite.T(), id, ctp.Version)

		modifiedP1 = &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Peer:      "test",
					Partition: tenancy.Partition,
				},
			},
		}

		suite.requireCTP(ctp, []*pbauth.Permission{modifiedP2}, []*pbauth.Permission{modifiedP1})

		rtest.RequireStatusCondition(suite.T(), ctp, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"sg1"}))

		tp1 = suite.client.WaitForNewVersion(suite.T(), tp1.Id, tp1.Version)
		rtest.RequireStatusCondition(suite.T(), tp1, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"sg1"}))

		// delete sameness group sg2
		suite.client.MustDelete(suite.T(), samenessGrpRes2.Id)

		ctp = suite.client.WaitForReconciliation(suite.T(), resource.ReplaceType(pbauth.ComputedTrafficPermissionsType, id), StatusKey)
		ctp = suite.client.WaitForNewVersion(suite.T(), id, ctp.Version)

		modifiedP2 = &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: "test",
					Peer:      resource.DefaultPeerName,
				},
			},
		}

		suite.requireCTP(ctp, []*pbauth.Permission{modifiedP2}, []*pbauth.Permission{modifiedP1})

		rtest.RequireStatusCondition(suite.T(), ctp, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"sg1", "sg2"}))

		rtest.RequireStatusCondition(suite.T(), tp1, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"sg1"}))

		tp2 = suite.client.WaitForNewVersion(suite.T(), tp2.Id, tp2.Version)
		rtest.RequireStatusCondition(suite.T(), tp2, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"sg2"}))

		// Creating Sameness Groups again
		resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg1").
			WithData(suite.T(), samenessGroupData).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		ctp = suite.client.WaitForReconciliation(suite.T(), resource.ReplaceType(pbauth.ComputedTrafficPermissionsType, id), StatusKey)
		ctp = suite.client.WaitForNewVersion(suite.T(), id, ctp.Version)

		modifiedP1 = &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: tenancy.Partition,
					Peer:      "test",
				},
				{
					Partition: tenancy.Partition,
					// TODO(peering/v2) revisit peer name
					// Peer:      tenancy.PeerName,
					Peer: resource.DefaultPeerName,
				},
				{
					Partition: "partition1",
					// TODO(peering/v2) revisit peer name
					// Peer:      tenancy.PeerName,
					Peer: resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      "peer1",
				},
			},
		}

		suite.requireCTP(ctp, []*pbauth.Permission{modifiedP2}, []*pbauth.Permission{modifiedP1})
		rtest.RequireStatusCondition(suite.T(), ctp, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"sg2"}))

		tp1 = suite.client.WaitForNewVersion(suite.T(), tp1.Id, tp1.Version)
		rtest.RequireStatusCondition(suite.T(), tp1, StatusKey, ConditionComputedTrafficPermission())

		rtest.RequireStatusCondition(suite.T(), tp2, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"sg2"}))

		resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg2").
			WithData(suite.T(), samenessGroup2Data).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		modifiedP2 = &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: "test",
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: "partition2",
					Peer:      resource.DefaultPeerName,
				},
				{
					Partition: tenancy.Partition,
					Peer:      "peer2",
				},
			},
		}

		ctp = suite.client.WaitForReconciliation(suite.T(), resource.ReplaceType(pbauth.ComputedTrafficPermissionsType, id), StatusKey)
		ctp = suite.client.WaitForNewVersion(suite.T(), id, ctp.Version)

		suite.requireCTP(ctp, []*pbauth.Permission{modifiedP2}, []*pbauth.Permission{modifiedP1})
		rtest.RequireStatusCondition(suite.T(), ctp, StatusKey, ConditionComputed("wi1", false))

		rtest.RequireStatusCondition(suite.T(), tp1, StatusKey, ConditionComputedTrafficPermission())

		tp2 = suite.client.WaitForNewVersion(suite.T(), tp2.Id, tp2.Version)
		rtest.RequireStatusCondition(suite.T(), tp2, StatusKey, ConditionComputedTrafficPermission())
	})
}

// This test tests the behaviour of the Controller when dealing with sameness group expansion
// which results in 0 sources
//
//  1. Register `workload-identity` resource.
//  2. Create a traffic permission which has two permissions which uses non existing sameness groups.
//  3. Asserts that computedTrafficPermissions is created with sameness group missing status.
//  4. Add one samenss group and assert that computedTrafficPermissions is updated.
//  5. Add other sameness group and assert that computedTrafficPermissions is updated with ComputedStatus
func (suite *controllerSuite) TestReconcile_SamenessGroupDoesNotExist() {
	ctrl := Controller(suite.mapper, suite.sgExpander)
	mgr := controller.NewManager(suite.client, testutil.Logger(suite.T()))
	mgr.Register(ctrl)
	mgr.SetRaftLeader(true)
	go mgr.Run(suite.ctx)

	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		// create the workload identity for which traffic permissions will be added
		workloadIdentity := rtest.Resource(pbauth.WorkloadIdentityType, "workload-identity").
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)

		// create traffic permissions which references empty reference groups
		permission1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					SamenessGroup: "local-sameness-group",
					IdentityName:  "workload-identity",
				}},
		}
		permission2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					SamenessGroup: "other-sameness-group",
					IdentityName:  "workload-identity",
				}},
		}
		tp := rtest.Resource(pbauth.TrafficPermissionsType, "traffic-permission").
			WithData(suite.T(), &pbauth.TrafficPermissions{
				Destination: &pbauth.Destination{
					IdentityName: "workload-identity",
				},
				Action:      pbauth.Action_ACTION_ALLOW,
				Permissions: []*pbauth.Permission{permission1, permission2},
			}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)

		computedTrafficPermissionsID := rtest.Resource(pbauth.ComputedTrafficPermissionsType, workloadIdentity.Id.Name).
			WithTenancy(tenancy).
			WithOwner(workloadIdentity.Id).ID()

		expectedComputedTrafficPermissionsData := rtest.Resource(pbauth.ComputedTrafficPermissionsType, workloadIdentity.Id.Name).
			WithData(suite.T(), &pbauth.ComputedTrafficPermissions{
				AllowPermissions: nil,
				BoundReferences:  []*pbresource.Reference{resource.ReferenceFromReferenceOrID(tp.Id)},
			}).
			WithTenancy(tenancy).
			Build().Data

		// Ensure that computedTrafficPermissions is created with sameness group missing status
		computedTrafficPermissions := suite.client.WaitForReconciliation(suite.T(), resource.ReplaceType(pbauth.ComputedTrafficPermissionsType, computedTrafficPermissionsID), StatusKey)
		rtest.RequireStatusCondition(suite.T(), computedTrafficPermissions, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"local-sameness-group", "other-sameness-group"}))
		prototest.AssertDeepEqual(suite.T(), expectedComputedTrafficPermissionsData, computedTrafficPermissions.Data)

		// Add local-sameness-group sameness group
		samenessGroupData := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer1",
					},
				},
			},
		}
		resourcetest.Resource(pbmulticluster.SamenessGroupType, "local-sameness-group").
			WithData(suite.T(), samenessGroupData).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		expectedComputedTrafficPermissionsData = rtest.Resource(pbauth.ComputedTrafficPermissionsType, workloadIdentity.Id.Name).
			WithData(suite.T(), &pbauth.ComputedTrafficPermissions{
				AllowPermissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								IdentityName: workloadIdentity.Id.Name,
								Namespace:    tenancy.Namespace,
								Partition:    tenancy.Partition,
								Peer:         resource.DefaultPeerName,
							},
							{
								IdentityName: workloadIdentity.Id.Name,
								Namespace:    tenancy.Namespace,
								Partition:    tenancy.Partition,
								Peer:         "peer1",
							},
						},
					},
				},
				BoundReferences: []*pbresource.Reference{resource.ReferenceFromReferenceOrID(tp.Id)},
			}).
			WithTenancy(tenancy).
			Build().Data

		// Ensure that computedTrafficPermissions was updated
		computedTrafficPermissions = suite.client.WaitForNewVersion(suite.T(), computedTrafficPermissionsID, computedTrafficPermissions.Version)
		rtest.RequireStatusCondition(suite.T(), computedTrafficPermissions, StatusKey, ConditionMissingSamenessGroup(tenancy.Partition, []string{"other-sameness-group"}))
		prototest.AssertDeepEqual(suite.T(), expectedComputedTrafficPermissionsData, computedTrafficPermissions.Data)

		// Add other-sameness-group sameness group
		samenessGroupData = &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: "partition1",
					},
				},
			},
		}
		resourcetest.Resource(pbmulticluster.SamenessGroupType, "other-sameness-group").
			WithData(suite.T(), samenessGroupData).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Write(suite.T(), suite.client)

		expectedComputedTrafficPermissionsData = rtest.Resource(pbauth.ComputedTrafficPermissionsType, workloadIdentity.Id.Name).
			WithData(suite.T(), &pbauth.ComputedTrafficPermissions{
				AllowPermissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								IdentityName: workloadIdentity.Id.Name,
								Namespace:    tenancy.Namespace,
								Partition:    tenancy.Partition,
								Peer:         resource.DefaultPeerName,
							},
							{
								IdentityName: workloadIdentity.Id.Name,
								Namespace:    tenancy.Namespace,
								Partition:    tenancy.Partition,
								Peer:         "peer1",
							},
						},
					},
					{
						Sources: []*pbauth.Source{
							{
								IdentityName: workloadIdentity.Id.Name,
								Namespace:    tenancy.Namespace,
								Partition:    tenancy.Partition,
								Peer:         resource.DefaultPeerName,
							},
							{
								IdentityName: workloadIdentity.Id.Name,
								Namespace:    tenancy.Namespace,
								Partition:    "partition1",
								Peer:         resource.DefaultPeerName,
							},
						},
					},
				},
				BoundReferences: []*pbresource.Reference{resource.ReferenceFromReferenceOrID(tp.Id)},
			}).
			WithTenancy(tenancy).
			Build().Data

		// Ensure that computedTrafficPermissions was updated
		computedTrafficPermissions = suite.client.WaitForNewVersion(suite.T(), computedTrafficPermissionsID, computedTrafficPermissions.Version)
		rtest.RequireStatusCondition(suite.T(), computedTrafficPermissions, StatusKey, ConditionComputed("workload-identity", false))
		prototest.AssertDeepEqual(suite.T(), expectedComputedTrafficPermissionsData, computedTrafficPermissions.Data)
	})
}

func (suite *controllerSuite) TestReconcile_CTPCreate_ReferencingTrafficPermissionsExistEnt() {
	// create dead-end traffic permissions
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		p1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "foo",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp1 := rtest.Resource(pbauth.TrafficPermissionsType, "tp1").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{p1},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		wi1ID := &pbresource.ID{
			Name:    "wi1",
			Type:    pbauth.ComputedTrafficPermissionsType,
			Tenancy: tp1.Id.Tenancy,
		}
		suite.requireTrafficPermissionsTracking(tp1, wi1ID)
		p2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "wi2",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp2 := rtest.Resource(pbauth.TrafficPermissionsType, "tp2").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{p2},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp2, wi1ID)
		// create the workload identity that they reference
		wi := rtest.Resource(pbauth.WorkloadIdentityType, "wi1").WithTenancy(tenancy).Write(suite.T(), suite.client)
		id := rtest.Resource(pbauth.ComputedTrafficPermissionsType, wi.Id.Name).WithTenancy(tenancy).WithOwner(wi.Id).ID()
		err := suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		// Ensure that the CTP was created
		ctp := suite.client.RequireResourceExists(suite.T(), id)
		suite.requireCTP(ctp, []*pbauth.Permission{p2}, []*pbauth.Permission{p1})
		rtest.RequireOwner(suite.T(), ctp, wi.Id, true)
	})
}

func (suite *controllerSuite) TestReconcile_WorkloadIdentityDelete_ReferencingTrafficPermissionsExistEnt() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		p1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "foo",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp1 := rtest.Resource(pbauth.TrafficPermissionsType, "tp1").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{p1},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		wi1ID := &pbresource.ID{
			Name:    "wi1",
			Type:    pbauth.ComputedTrafficPermissionsType,
			Tenancy: tp1.Id.Tenancy,
		}
		suite.requireTrafficPermissionsTracking(tp1, wi1ID)
		p2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "wi2",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp2 := rtest.Resource(pbauth.TrafficPermissionsType, "tp2").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{p2},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp2, wi1ID)
		// create the workload identity that they reference
		wi := rtest.Resource(pbauth.WorkloadIdentityType, "wi1").WithTenancy(tenancy).Write(suite.T(), suite.client)
		id := rtest.Resource(pbauth.ComputedTrafficPermissionsType, wi.Id.Name).WithTenancy(tenancy).WithOwner(wi.Id).ID()
		err := suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)
		// delete the workload identity
		suite.client.MustDelete(suite.T(), wi.Id)
		// re-reconcile: should untrack the CTP
		err = suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)
	})
}

func (suite *controllerSuite) TestReconcile_TrafficPermissionsCreate_DestinationWorkloadIdentityExistsEnt() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		// create the workload identity to be referenced
		wi := rtest.Resource(pbauth.WorkloadIdentityType, "wi1").WithTenancy(tenancy).Write(suite.T(), suite.client)
		id := rtest.Resource(pbauth.ComputedTrafficPermissionsType, wi.Id.Name).WithTenancy(tenancy).WithOwner(wi.Id).ID()
		err := suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)
		ctpResource := suite.client.RequireResourceExists(suite.T(), id)
		assertCTPDefaultStatus(suite.T(), ctpResource, true)
		// create traffic permissions
		p1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "foo",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp1 := rtest.Resource(pbauth.TrafficPermissionsType, "tp1").WithTenancy(tenancy).WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{p1},
		}).Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp1, id)
		p2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "wi2",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp2 := rtest.Resource(pbauth.TrafficPermissionsType, "tp2").WithTenancy(tenancy).WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{p2},
		}).Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp2, id)
		err = suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		// Ensure that the CTP was updated
		ctpResource = suite.client.RequireResourceExists(suite.T(), id)
		suite.requireCTP(ctpResource, []*pbauth.Permission{p2}, []*pbauth.Permission{p1})
		rtest.RequireOwner(suite.T(), ctpResource, wi.Id, true)
		assertCTPDefaultStatus(suite.T(), ctpResource, false)

		// Add another TP
		p3 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "wi3",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp3 := rtest.Resource(pbauth.TrafficPermissionsType, "tp3").WithTenancy(tenancy).WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{p3},
		}).Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp3, id)
		err = suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		// Ensure that the CTP was updated
		ctpResource = suite.client.RequireResourceExists(suite.T(), id)
		suite.requireCTP(ctpResource, []*pbauth.Permission{p2}, []*pbauth.Permission{p1, p3})
		rtest.RequireOwner(suite.T(), ctpResource, wi.Id, true)
		assertCTPDefaultStatus(suite.T(), ctpResource, false)

		// Delete the traffic permissions without updating the caches. Ensure is default is right even when the caches contain stale data.
		suite.client.MustDelete(suite.T(), tp1.Id)
		suite.client.MustDelete(suite.T(), tp2.Id)
		suite.client.MustDelete(suite.T(), tp3.Id)
		err = suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)
		ctpResource = suite.client.RequireResourceExists(suite.T(), id)
		suite.requireCTP(ctpResource, []*pbauth.Permission{}, []*pbauth.Permission{})
		rtest.RequireOwner(suite.T(), ctpResource, wi.Id, true)
		assertCTPDefaultStatus(suite.T(), ctpResource, true)
	})
}

func (suite *controllerSuite) TestReconcile_TrafficPermissionsDelete_DestinationWorkloadIdentityExistsEnt() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		// create the workload identity to be referenced
		wi := rtest.Resource(pbauth.WorkloadIdentityType, "wi1").WithTenancy(tenancy).Write(suite.T(), suite.client)
		id := rtest.Resource(pbauth.ComputedTrafficPermissionsType, wi.Id.Name).WithTenancy(tenancy).WithOwner(wi.Id).ID()
		err := suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)
		// create traffic permissions
		p1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "foo",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp1 := rtest.Resource(pbauth.TrafficPermissionsType, "tp1").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{p1},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp1, id)
		p2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "wi2",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp2 := rtest.Resource(pbauth.TrafficPermissionsType, "tp2").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{p2},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp2, id)
		err = suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		ctp := suite.client.RequireResourceExists(suite.T(), id)
		suite.requireCTP(ctp, []*pbauth.Permission{p2}, []*pbauth.Permission{p1})
		rtest.RequireOwner(suite.T(), ctp, wi.Id, true)

		// Delete TP2
		suite.client.MustDelete(suite.T(), tp2.Id)
		err = suite.reconciler.Reconcile(suite.ctx, suite.rt, controller.Request{ID: id})
		require.NoError(suite.T(), err)

		// Ensure that the CTP was updated
		ctp = suite.client.RequireResourceExists(suite.T(), id)
		suite.requireCTP(ctp, []*pbauth.Permission{}, []*pbauth.Permission{p1})

		// Ensure TP2 is untracked
		newTps := suite.mapper.GetTrafficPermissionsForCTP(ctp.Id)
		require.Len(suite.T(), newTps, 1)
		require.Equal(suite.T(), newTps[0].Name, tp1.Id.Name)
	})
}

func (suite *controllerSuite) TestReconcile_TrafficPermissionsDelete_DestinationWorkloadIdentityDoesNotExistEnt() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		// create traffic permissions
		p1 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "foo",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp1 := rtest.Resource(pbauth.TrafficPermissionsType, "tp1").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{p1},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		wi1ID := &pbresource.ID{
			Name:    "wi1",
			Type:    pbauth.ComputedTrafficPermissionsType,
			Tenancy: tp1.Id.Tenancy,
		}
		suite.requireTrafficPermissionsTracking(tp1, wi1ID)
		p2 := &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					IdentityName: "wi2",
					Namespace:    "default",
					Partition:    "default",
					Peer:         "local",
				}},
		}
		tp2 := rtest.Resource(pbauth.TrafficPermissionsType, "tp2").WithData(suite.T(), &pbauth.TrafficPermissions{
			Destination: &pbauth.Destination{
				IdentityName: "wi1",
			},
			Action:      pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{p2},
		}).
			WithTenancy(tenancy).
			Write(suite.T(), suite.client)
		suite.requireTrafficPermissionsTracking(tp2, wi1ID)
		// Delete TP2
		suite.client.MustDelete(suite.T(), tp2.Id)
		// Ensure that no CTPs exist
		rsp, err := suite.client.List(suite.ctx, &pbresource.ListRequest{
			Type:    pbauth.ComputedTrafficPermissionsType,
			Tenancy: resource.DefaultNamespacedTenancy(),
		})
		require.NoError(suite.T(), err)
		require.Empty(suite.T(), rsp.Resources)
	})
}
