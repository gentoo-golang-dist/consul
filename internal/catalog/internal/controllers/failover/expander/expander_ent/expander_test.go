//go:build consulent

package expander_ent

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/controller/cache"
	"github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

type expanderSuite struct {
	suite.Suite
	ctx       context.Context
	cache     cache.Cache
	rt        controller.Runtime
	tenancies []*pbresource.Tenancy

	samenessGroupExpander *SamenessGroupExpander
}

func (suite *expanderSuite) SetupTest() {
	suite.ctx = testutil.TestContext(suite.T())
	suite.tenancies = rtest.TestTenancies()

	suite.samenessGroupExpander = New()

	suite.cache = cache.New()
	suite.cache.AddType(pbmulticluster.SamenessGroupType)
	suite.rt = controller.Runtime{
		Cache:  suite.cache,
		Logger: testutil.Logger(suite.T()),
	}
}

func TestExpander(t *testing.T) {
	suite.Run(t, new(expanderSuite))
}
func (suite *expanderSuite) Test_ComputeFailoverDestinationsFromSamenessGroup() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		samenessGroupData := &pbmulticluster.SamenessGroup{
			Members: []*pbmulticluster.SamenessGroupMember{
				{
					Member: &pbmulticluster.SamenessGroupMember_Partition{
						Partition: "part-1",
					},
				},
				{
					Member: &pbmulticluster.SamenessGroupMember_Peer{
						Peer: "peer-1",
					},
				},
			},
		}

		sg1 := rtest.Resource(pbmulticluster.SamenessGroupType, "sg1").
			WithData(suite.T(), samenessGroupData).
			WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
			Build()
		require.NoError(suite.T(), suite.cache.Insert(sg1))

		fpData := &pbcatalog.FailoverPolicy{
			PortConfigs: map[string]*pbcatalog.FailoverConfig{
				"http": {
					SamenessGroup: "sg1",
				},
			},
		}
		fp := rtest.Resource(pbcatalog.FailoverPolicyType, "apisvc").
			WithData(suite.T(), fpData).
			WithTenancy(tenancy).
			Build()
		decFp, err := resource.Decode[*pbcatalog.FailoverPolicy](fp)
		require.NoError(suite.T(), err)
		dests, missingSg, err := suite.samenessGroupExpander.ComputeFailoverDestinationsFromSamenessGroup(suite.rt, decFp.Id, "sg1", "http")
		require.NoError(suite.T(), err)
		require.Equal(suite.T(), "", missingSg)
		expectedSvcPart := resource.Reference(rtest.Resource(pbcatalog.ServiceType, fp.Id.Name).WithTenancy(&pbresource.Tenancy{
			Partition: "part-1",
			Namespace: tenancy.Namespace,
			PeerName:  resource.DefaultPeerName,
		}).ID(), "")
		expectedSvcPeer := resource.Reference(rtest.Resource(pbcatalog.ServiceType, fp.Id.Name).WithTenancy(&pbresource.Tenancy{
			Partition: tenancy.Partition,
			Namespace: tenancy.Namespace,
			PeerName:  "peer-1",
		}).ID(), "")
		expectedDests := []*pbcatalog.FailoverDestination{
			{
				Ref:  expectedSvcPart,
				Port: "http",
			},
			{
				Ref:  expectedSvcPeer,
				Port: "http",
			},
		}
		require.Equal(suite.T(), expectedDests, dests)

		require.NoError(suite.T(), suite.cache.Delete(sg1))
		dests, missingSg, err = suite.samenessGroupExpander.ComputeFailoverDestinationsFromSamenessGroup(suite.rt, decFp.Id, "sg1", "http")
		require.NoError(suite.T(), err)
		require.Equal(suite.T(), "sg1", missingSg)
		expectedDests = nil
		require.Equal(suite.T(), expectedDests, dests)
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
