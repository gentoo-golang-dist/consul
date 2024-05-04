//go:build consulent

package expander_ent

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/auth/internal/types"
	"github.com/hashicorp/consul/internal/catalog"
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/multicluster"
	"github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/proto/private/prototest"
	"github.com/hashicorp/consul/sdk/testutil"
)

type expanderSuite struct {
	suite.Suite
	ctx       context.Context
	client    *rtest.Client
	rt        controller.Runtime
	tenancies []*pbresource.Tenancy

	samenessGroupExpander *SamenessGroupExpander
}

func (suite *expanderSuite) SetupTest() {
	suite.ctx = testutil.TestContext(suite.T())
	suite.tenancies = rtest.TestTenancies()
	client := svctest.NewResourceServiceBuilder().
		WithRegisterFns(types.Register, catalog.RegisterTypes, multicluster.RegisterTypes).
		WithTenancies(suite.tenancies...).
		WithTenancies(rtest.Tenancy("foobar.default")).
		Run(suite.T())

	suite.samenessGroupExpander = New()

	suite.client = rtest.NewClient(client)
	suite.rt = controller.Runtime{
		Client: suite.client,
		Logger: testutil.Logger(suite.T()),
	}
}

func TestExpander(t *testing.T) {
	suite.Run(t, new(expanderSuite))
}

func (suite *expanderSuite) TestExpand_NoSamenessGroupPresent() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		req := controller.Request{
			ID: &pbresource.ID{
				Tenancy: tenancy,
			},
		}
		tp1 := &pbauth.TrafficPermissions{
			Action: pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{
				{
					Sources: []*pbauth.Source{
						{
							Peer: "peer1",
						},
						{
							IdentityName: "id1",
						},
						{
							Namespace: "ns1",
						},
					},
				},
			},
		}
		original := tp1.DeepCopy()
		sgMap, err := suite.samenessGroupExpander.List(suite.ctx, suite.rt, req)

		require.NoError(suite.T(), err)

		suite.samenessGroupExpander.Expand(tp1, sgMap)

		prototest.AssertDeepEqual(suite.T(), tp1, original)
	})
}

func (suite *expanderSuite) TestExpand_SamenessGroupPresent() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		req := controller.Request{
			ID: &pbresource.ID{
				Tenancy: tenancy,
			},
		}
		samenessGroupData := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer3",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		suite.writeSamenessGroup("sg1", tenancy, samenessGroupData)
		samenessGroupData2 := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer4",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		suite.writeSamenessGroup("sg2", tenancy, samenessGroupData2)

		tp1 := &pbauth.TrafficPermissions{
			Action: pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{
				{
					Sources: []*pbauth.Source{
						{
							IdentityName: "id1",
						},
						{
							Namespace: "ns1",
						},
						{
							Partition: "part1",
						},
						{
							Peer: "peer1",
						},
						{
							SamenessGroup: "sg1",
						},
						{
							Exclude: []*pbauth.ExcludeSource{
								{
									IdentityName: "idne1",
								},
								{
									Namespace: "ns1",
								},
								{
									Partition: "parte1",
								},
								{
									Peer: "per1",
								},
								{
									SamenessGroup: "sg1",
								},
							},
						},
					},
				},
			},
		}

		tp2 := &pbauth.TrafficPermissions{
			Action: pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{
				{
					Sources: []*pbauth.Source{
						{
							IdentityName: "id2",
						},
						{
							Namespace: "ns2",
						},
						{
							Partition: "part2",
						},
						{
							Peer: "peer2",
						},
						{
							SamenessGroup: "sg2",
						},
						{
							Exclude: []*pbauth.ExcludeSource{
								{
									IdentityName: "idne2",
								},
								{
									Namespace: "ns2",
								},
								{
									Partition: "parte2",
								},
								{
									Peer: "per2",
								},
								{
									SamenessGroup: "sg2",
								},
							},
						},
					},
				},
			},
		}

		expectedPermissions1 := []*pbauth.Permission{
			{
				Sources: []*pbauth.Source{
					{
						IdentityName: "id1",
					},
					{
						Namespace: "ns1",
					},
					{
						Partition: "part1",
					},
					{
						Peer: "peer1",
					},
					{
						Partition: tenancy.Partition,
						Peer:      resource.DefaultPeerName,
					},
					{
						Peer: "peer3",
					},
					{
						Exclude: []*pbauth.ExcludeSource{
							{
								IdentityName: "idne1",
							},
							{
								Namespace: "ns1",
							},
							{
								Partition: "parte1",
							},
							{
								Peer: "per1",
							},
							{
								Partition: tenancy.Partition,
							},
							{
								Peer: "peer3",
							},
						},
					},
				},
			},
		}

		expectedPermissions2 := []*pbauth.Permission{
			{
				Sources: []*pbauth.Source{
					{
						IdentityName: "id2",
					},
					{
						Namespace: "ns2",
					},
					{
						Partition: "part2",
					},
					{
						Peer: "peer2",
					},
					{
						Partition: tenancy.Partition,
						Peer:      resource.DefaultPeerName,
					},
					{
						Peer: "peer4",
					},
					{
						Exclude: []*pbauth.ExcludeSource{
							{
								IdentityName: "idne2",
							},
							{
								Namespace: "ns2",
							},
							{
								Partition: "parte2",
							},
							{
								Peer: "per2",
							},
							{
								Partition: tenancy.Partition,
							},
							{
								Peer: "peer4",
							},
						},
					},
				},
			},
		}

		sgMap, err := suite.samenessGroupExpander.List(suite.ctx, suite.rt, req)

		require.NoError(suite.T(), err)

		permissions, missingSgs := suite.samenessGroupExpander.Expand(tp1, sgMap)
		require.NoError(suite.T(), err)
		require.Equal(suite.T(), len(missingSgs), 0)

		prototest.AssertDeepEqual(suite.T(), expectedPermissions1, permissions)

		permissions, missingSgs = suite.samenessGroupExpander.Expand(tp2, sgMap)
		require.Equal(suite.T(), len(missingSgs), 0)
		require.NoError(suite.T(), err)

		prototest.AssertDeepEqual(suite.T(), expectedPermissions2, permissions)
	})
}

func (suite *expanderSuite) TestExpand_SamenessGroupMissing() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		req := controller.Request{
			ID: &pbresource.ID{
				Tenancy: tenancy,
			},
		}

		tp1 := &pbauth.TrafficPermissions{
			Action: pbauth.Action_ACTION_ALLOW,
			Permissions: []*pbauth.Permission{
				{
					Sources: []*pbauth.Source{
						{
							Peer: "peer1",
						},
						{
							SamenessGroup: "sg1",
						},
					},
				},
			},
		}

		tp2 := &pbauth.TrafficPermissions{
			Action: pbauth.Action_ACTION_DENY,
			Permissions: []*pbauth.Permission{
				{
					Sources: []*pbauth.Source{
						{
							Peer: "peer2",
						},
						{
							SamenessGroup: "sg2",
						},
					},
				},
			},
		}
		expectedPermissions1 := []*pbauth.Permission{
			{
				Sources: []*pbauth.Source{
					{
						Peer: "peer1",
					},
				},
			},
		}

		expectedPermissions2 := []*pbauth.Permission{
			{
				Sources: []*pbauth.Source{
					{
						Peer: "peer2",
					},
				},
			},
		}
		sgMap, err := suite.samenessGroupExpander.List(suite.ctx, suite.rt, req)

		require.NoError(suite.T(), err)

		permissions, missingSgs := suite.samenessGroupExpander.Expand(tp1, sgMap)
		require.NoError(suite.T(), err)
		prototest.AssertDeepEqual(suite.T(), expectedPermissions1, permissions)
		require.Equal(suite.T(), missingSgs, []string{"sg1"})

		permissions, missingSgs = suite.samenessGroupExpander.Expand(tp2, sgMap)
		require.NoError(suite.T(), err)
		prototest.AssertDeepEqual(suite.T(), expectedPermissions2, permissions)
		require.Equal(suite.T(), missingSgs, []string{"sg2"})
	})
}

func (suite *expanderSuite) TestExpand_ExpandedZeroSourcePermissionAreIgnored() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {

		req := controller.Request{
			ID: &pbresource.ID{
				Tenancy: tenancy,
			},
		}

		samenessGroupData := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer3",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		suite.writeSamenessGroup("valid-sameness-group", tenancy, samenessGroupData)

		sgMap, err := suite.samenessGroupExpander.List(suite.ctx, suite.rt, req)
		require.NoError(suite.T(), err)

		type testCase struct {
			name                string
			trafficPermission   *pbauth.TrafficPermissions
			expectedPermissions []*pbauth.Permission
			missingSg           []string
		}

		run := func(t *testing.T, tc testCase) {
			permissions, missingSgs := suite.samenessGroupExpander.Expand(tc.trafficPermission, sgMap)
			require.NoError(suite.T(), err)
			prototest.AssertDeepEqual(suite.T(), tc.expectedPermissions, permissions)
			require.Equal(suite.T(), missingSgs, tc.missingSg)
		}

		tt := []testCase{
			{
				name: "one permission with missing sameness group",
				trafficPermission: &pbauth.TrafficPermissions{
					Action: pbauth.Action_ACTION_ALLOW,
					Permissions: []*pbauth.Permission{
						{
							Sources: []*pbauth.Source{
								{
									SamenessGroup: "sg1",
								},
							},
						},
					},
				},
				expectedPermissions: nil,
				missingSg:           []string{"sg1"},
			},
			{
				name: "two permissions with one invalid",
				trafficPermission: &pbauth.TrafficPermissions{
					Action: pbauth.Action_ACTION_ALLOW,
					Permissions: []*pbauth.Permission{
						{
							Sources: []*pbauth.Source{
								{
									SamenessGroup: "sg1",
								},
							},
						},
						{
							Sources: []*pbauth.Source{
								{
									Peer: "peer1",
								},
							},
						},
					},
				},
				expectedPermissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								Peer: "peer1",
							},
						},
					},
				},
				missingSg: []string{"sg1"},
			},
			{
				name: "one permission with missing sameness groups",
				trafficPermission: &pbauth.TrafficPermissions{
					Action: pbauth.Action_ACTION_ALLOW,
					Permissions: []*pbauth.Permission{
						{
							Sources: []*pbauth.Source{
								{
									SamenessGroup: "sg1",
								},
								{
									SamenessGroup: "sg2",
								},
							},
						},
					},
				},
				expectedPermissions: nil,
				missingSg:           []string{"sg1", "sg2"},
			},
			{
				name: "With a source having valid sameness group",
				trafficPermission: &pbauth.TrafficPermissions{
					Action: pbauth.Action_ACTION_ALLOW,
					Permissions: []*pbauth.Permission{
						{
							Sources: []*pbauth.Source{
								{
									SamenessGroup: "sg1",
								},
								{
									SamenessGroup: "sg2",
								},
							},
						},
						{
							Sources: []*pbauth.Source{
								{
									SamenessGroup: "valid-sameness-group",
								},
								{
									SamenessGroup: "sg2",
								},
							},
						},
					},
				},
				expectedPermissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								Partition: tenancy.Partition,
								Peer:      resource.DefaultPeerName,
							},
							{
								Peer: "peer3",
							},
						},
					},
				},
				missingSg: []string{"sg1", "sg2"},
			},
		}
		for _, tc := range tt {
			suite.T().Run(tc.name, func(t *testing.T) {
				run(t, tc)
			})
		}

	})
}

func (suite *expanderSuite) runTestCaseWithTenancies(testFunc func(*pbresource.Tenancy)) {
	for _, tenancy := range suite.tenancies {
		suite.Run(suite.appendTenancyInfo(tenancy), func() {
			testFunc(tenancy)
		})
	}
}

func (suite *expanderSuite) appendTenancyInfo(tenancy *pbresource.Tenancy) string {
	return fmt.Sprintf("%s_Namespace_%s_Partition", tenancy.Namespace, tenancy.Partition)
}

func (suite *expanderSuite) writeSamenessGroup(name string, tenancy *pbresource.Tenancy, data *pbmulticluster.SamenessGroup) {
	rtest.Resource(pbmulticluster.SamenessGroupType, name).
		WithData(suite.T(), data).
		WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
		Write(suite.T(), suite.client)
}

func TestHasReferencedSamenessGroups(t *testing.T) {
	type testCase struct {
		tp       *pbauth.TrafficPermissions
		expected bool
	}
	testCases := []*testCase{
		{
			tp: &pbauth.TrafficPermissions{
				Permissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								SamenessGroup: "sg1",
							},
						},
					},
				},
			},
			expected: true,
		},
		{
			tp: &pbauth.TrafficPermissions{
				Permissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								Peer: "peer",
							},
						},
					},
				},
			},
			expected: false,
		},
	}
	for _, tc := range testCases {
		require.Equal(t, HasReferencedSamenessGroups(tc.tp), tc.expected)
	}
}
