//go:build consulent

package expander_ent

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/catalog"
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/multicluster/internal/types"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2"
	pbmulticlusterv2beta1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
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
		WithRegisterFns(types.Register, catalog.RegisterTypes).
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

func (suite *expanderSuite) TestExpand_NoSamenessGroupsPresent() {
	consumers := []*pbmulticluster.ExportedServicesConsumer{
		constructConsumer("peer-1", "peer"),
		constructConsumer("part-1", "partition"),
		constructConsumer("sg-1", "sameness_group"),
	}

	expandedConsumers, err := suite.samenessGroupExpander.Expand(consumers, nil)
	require.NoError(suite.T(), err)

	require.True(suite.T(), reflect.DeepEqual([]string{"peer-1"}, expandedConsumers.Peers))
	require.True(suite.T(), reflect.DeepEqual([]string{"part-1"}, expandedConsumers.Partitions))
	require.Len(suite.T(), expandedConsumers.MissingSamenessGroups, 1)
	require.Contains(suite.T(), expandedConsumers.MissingSamenessGroups, "sg-1")
}

func (suite *expanderSuite) TestExpand_SingleSamenessGroupConsumerGetsExpanded() {
	consumers := []*pbmulticluster.ExportedServicesConsumer{
		constructConsumer("peer-1", "peer"),
		constructConsumer("part-1", "partition"),
		constructConsumer("sg-1", "sameness_group"),
		constructConsumer("sg-2", "sameness_group"),
		constructConsumer("sg-3", "sameness_group"),
	}

	samenessGroupNameToMemberMap := map[string][]*pbmulticlusterv2beta1.SamenessGroupMember{
		"sg-1": {
			constructSamenessGroupMember("peer-3", "peer"),
			constructSamenessGroupMember("peer-1", "peer"),
			constructSamenessGroupMember("part-2", "partition"),
			constructSamenessGroupMember("part-1", "partition"),
		},
	}

	expandedConsumers, err := suite.samenessGroupExpander.Expand(consumers, samenessGroupNameToMemberMap)
	require.NoError(suite.T(), err)

	require.True(suite.T(), reflect.DeepEqual([]string{"peer-1", "peer-3"}, expandedConsumers.Peers))
	require.True(suite.T(), reflect.DeepEqual([]string{"part-1", "part-2"}, expandedConsumers.Partitions))
	require.Len(suite.T(), expandedConsumers.MissingSamenessGroups, 2)
	require.Contains(suite.T(), expandedConsumers.MissingSamenessGroups, "sg-2")
	require.Contains(suite.T(), expandedConsumers.MissingSamenessGroups, "sg-3")
}

func (suite *expanderSuite) TestExpand_MultipleSamenessGroupConsumersGetExpanded() {
	consumers := []*pbmulticluster.ExportedServicesConsumer{
		constructConsumer("peer-1", "peer"),
		constructConsumer("part-1", "partition"),
		constructConsumer("sg-1", "sameness_group"),
		constructConsumer("sg-2", "sameness_group"),
	}

	samenessGroupNameToMemberMap := map[string][]*pbmulticlusterv2beta1.SamenessGroupMember{
		"sg-1": {
			constructSamenessGroupMember("peer-3", "peer"),
			constructSamenessGroupMember("peer-1", "peer"),
			constructSamenessGroupMember("part-2", "partition"),
			constructSamenessGroupMember("part-1", "partition"),
		},
		"sg-2": {
			constructSamenessGroupMember("peer-4", "peer"),
			constructSamenessGroupMember("foobar", "partition"),
			constructSamenessGroupMember("part-2", "partition"),
		},
	}

	expandedConsumers, err := suite.samenessGroupExpander.Expand(consumers, samenessGroupNameToMemberMap)
	require.NoError(suite.T(), err)

	require.True(suite.T(), reflect.DeepEqual([]string{"peer-1", "peer-3", "peer-4"}, expandedConsumers.Peers))
	require.True(suite.T(), reflect.DeepEqual([]string{"foobar", "part-1", "part-2"}, expandedConsumers.Partitions))
	require.Len(suite.T(), expandedConsumers.MissingSamenessGroups, 0)
}

func (suite *expanderSuite) TestList_NoSamenessGroupsPresent() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		req := controller.Request{
			ID: &pbresource.ID{
				Tenancy: tenancy,
			},
		}

		res, err := suite.samenessGroupExpander.List(suite.ctx, suite.rt, req)
		require.NoError(suite.T(), err)
		require.Len(suite.T(), res, 0)
	})
}

func (suite *expanderSuite) TestList_SamenessGroupsPresentInADifferentPartition() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		req := controller.Request{
			ID: &pbresource.ID{
				Tenancy: tenancy,
			},
		}

		samenessGroupData := &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-4",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "foobar",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		suite.writeSamenessGroup("sg-2", &pbresource.Tenancy{Partition: "foobar"}, samenessGroupData)

		res, err := suite.samenessGroupExpander.List(suite.ctx, suite.rt, req)
		require.NoError(suite.T(), err)
		require.Len(suite.T(), res, 0)
	})
}

func (suite *expanderSuite) TestList_SamenessGroupsPresent() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		req := controller.Request{
			ID: &pbresource.ID{
				Tenancy: tenancy,
			},
		}

		samenessGroupData := &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-3",
					},
				},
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
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "part-1",
					},
				},
			},
		}
		suite.writeSamenessGroup("sg-1", tenancy, samenessGroupData)

		samenessGroupData = &pbmulticlusterv2beta1.SamenessGroup{
			Members: []*pbmulticlusterv2beta1.SamenessGroupMember{
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
						Peer: "peer-4",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: "foobar",
					},
				},
				{
					Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
						Partition: tenancy.Partition,
					},
				},
			},
		}
		suite.writeSamenessGroup("sg-2", tenancy, samenessGroupData)

		res, err := suite.samenessGroupExpander.List(suite.ctx, suite.rt, req)
		require.NoError(suite.T(), err)
		require.Len(suite.T(), res, 2)
	})
}

func (suite *expanderSuite) writeSamenessGroup(name string, tenancy *pbresource.Tenancy, data *pbmulticlusterv2beta1.SamenessGroup) {
	rtest.Resource(pbmulticlusterv2beta1.SamenessGroupType, name).
		WithData(suite.T(), data).
		WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
		Write(suite.T(), suite.client)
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

func constructConsumer(name, consumerType string) *pbmulticluster.ExportedServicesConsumer {
	switch consumerType {
	case "peer":
		return &pbmulticluster.ExportedServicesConsumer{
			ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Peer{
				Peer: name,
			},
		}
	case "partition":
		return &pbmulticluster.ExportedServicesConsumer{
			ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_Partition{
				Partition: name,
			},
		}
	case "sameness_group":
		return &pbmulticluster.ExportedServicesConsumer{
			ConsumerTenancy: &pbmulticluster.ExportedServicesConsumer_SamenessGroup{
				SamenessGroup: name,
			},
		}
	default:
		panic("unexpected consumer type")
	}
}

func constructSamenessGroupMember(name, memberType string) *pbmulticlusterv2beta1.SamenessGroupMember {
	switch memberType {
	case "peer":
		return &pbmulticlusterv2beta1.SamenessGroupMember{
			Member: &pbmulticlusterv2beta1.SamenessGroupMember_Peer{
				Peer: name,
			},
		}
	case "partition":
		return &pbmulticlusterv2beta1.SamenessGroupMember{
			Member: &pbmulticlusterv2beta1.SamenessGroupMember_Partition{
				Partition: name,
			},
		}
	default:
		panic("unexpected member type for sameness group")
	}
}
