//go:build consulent

package trafficpermissions

import (
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/resource/resourcetest"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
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
					Peer:      tenancy.PeerName,
				},
				{
					Partition: "partition1",
					Peer:      tenancy.PeerName,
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
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition, PeerName: resource.DefaultPeerName}).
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
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition, PeerName: resource.DefaultPeerName}).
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

		//update sameness groups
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
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition, PeerName: resource.DefaultPeerName}).
			Write(suite.T(), suite.client)

		resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg2").
			WithData(suite.T(), samenessGroupData2New).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition, PeerName: resource.DefaultPeerName}).
			Write(suite.T(), suite.client)

		modifiedP1 = &pbauth.Permission{
			Sources: []*pbauth.Source{
				{
					Partition: tenancy.Partition,
					Peer:      "test",
				},
				{
					Partition: tenancy.Partition,
					Peer:      tenancy.PeerName,
				},
				{
					Partition: "partition3",
					Peer:      tenancy.PeerName,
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

		//delete sameness groups
		//delete sameness group sg1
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

		//delete sameness group sg2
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

		//Creating Sameness Groups again
		resourcetest.Resource(pbmulticluster.SamenessGroupType, "sg1").
			WithData(suite.T(), samenessGroupData).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition, PeerName: resource.DefaultPeerName}).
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
					Peer:      tenancy.PeerName,
				},
				{
					Partition: "partition1",
					Peer:      tenancy.PeerName,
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
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition, PeerName: resource.DefaultPeerName}).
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
