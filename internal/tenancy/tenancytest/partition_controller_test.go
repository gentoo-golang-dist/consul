//go:build consulent

package tenancytest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	svc "github.com/hashicorp/consul/agent/grpc-external/services/resource"
	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/internal/tenancy"
	"github.com/hashicorp/consul/internal/tenancy/internal/controllers/partition"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

// Due to a circular dependency, this test can't reside in the package next to the controller it is testing.

type testSuite struct {
	suite.Suite

	client  *rtest.Client
	runtime controller.Runtime
	ctl     controller.Reconciler
	ctx     context.Context
}

func (ts *testSuite) SetupTest() {
	tenancyBridge := tenancy.NewV2TenancyBridge()
	config := svc.Config{TenancyBridge: tenancyBridge, UseV2Tenancy: true}
	resourceClient := svctest.RunResourceServiceWithConfig(ts.T(), config, tenancy.RegisterTypes)
	tenancyBridge.WithClient(resourceClient)
	ts.client = rtest.NewClient(resourceClient)
	ts.runtime = controller.Runtime{Client: resourceClient, Logger: testutil.Logger(ts.T())}
	ts.ctx = testutil.TestContext(ts.T())
	ts.ctl = &partition.Reconciler{}
}

func (ts *testSuite) waitForReconciliation(id *pbresource.ID, reason string) {
	ts.T().Helper()

	retry.Run(ts.T(), func(r *retry.R) {
		rsp, err := ts.client.Read(context.Background(), &pbresource.ReadRequest{
			Id: id,
		})
		require.NoError(r, err)

		status, found := rsp.Resource.Status[partition.StatusKey]
		require.True(r, found)
		require.Len(r, status.Conditions, 1)
		require.Equal(r, reason, status.Conditions[0].Reason)
	})
}

func (ts *testSuite) TestController() {
	mgr := controller.NewManager(ts.client, testutil.Logger(ts.T()))
	mgr.Register(partition.Controller())
	mgr.SetRaftLeader(true)
	ctx, cancel := context.WithCancel(context.Background())
	ts.T().Cleanup(cancel)
	go mgr.Run(ctx)

	// Create partition ap1
	ap1 := rtest.Resource(pbtenancy.PartitionType, "ap1").
		WithTenancy(resource.DefaultClusteredTenancy()).
		WithData(ts.T(), &pbtenancy.Partition{Description: "admin partition 1"}).
		Write(ts.T(), ts.client)

	// Wait for it to be accepted
	ts.waitForReconciliation(ap1.Id, partition.AcceptedOKReason)

	// Verify partition finalizer added
	ap1 = ts.client.RequireResourceMeta(ts.T(), ap1.Id, resource.FinalizerKey, partition.StatusKey)

	// Verify default namespace created
	ts.client.RequireResourceExists(ts.T(), &pbresource.ID{
		Name:    resource.DefaultNamespaceName,
		Type:    pbtenancy.NamespaceType,
		Tenancy: &pbresource.Tenancy{Partition: ap1.Id.Name},
	})
}

func TestControllerSuite(t *testing.T) {
	suite.Run(t, new(testSuite))
}
