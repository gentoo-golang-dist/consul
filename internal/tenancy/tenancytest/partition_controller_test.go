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
	"github.com/hashicorp/consul/internal/resource/demo"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/internal/tenancy"
	"github.com/hashicorp/consul/internal/tenancy/internal/controllers/common"
	"github.com/hashicorp/consul/internal/tenancy/internal/controllers/partition"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	pbdemo "github.com/hashicorp/consul/proto/private/pbdemo/v1"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

// Due to a circular dependency, this test can't reside in the package next to the controller it is testing.

type testSuite struct {
	suite.Suite

	client   *rtest.Client
	runtime  controller.Runtime
	ctx      context.Context
	registry resource.Registry
}

func (ts *testSuite) SetupTest() {
	ts.registry = resource.NewRegistry()
	tenancyBridge := tenancy.NewV2TenancyBridge()
	config := svc.Config{TenancyBridge: tenancyBridge, Registry: ts.registry, UseV2Tenancy: true}
	resourceClient := svctest.RunResourceServiceWithConfig(ts.T(), config, tenancy.RegisterTypes, demo.RegisterTypes)
	tenancyBridge.WithClient(resourceClient)
	ts.client = rtest.NewClient(resourceClient)
	ts.runtime = controller.Runtime{Client: resourceClient, Logger: testutil.Logger(ts.T())}
	ts.ctx = testutil.TestContext(ts.T())

	mgr := controller.NewManager(ts.client, testutil.Logger(ts.T()))
	mgr.Register(partition.Controller(ts.registry))
	mgr.SetRaftLeader(true)
	ctx, cancel := context.WithCancel(context.Background())
	ts.T().Cleanup(cancel)
	go mgr.Run(ctx)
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

func (ts *testSuite) TestController_HappyPath() {
	//ts.T().Skip()

	// Create partition ap1
	ap1 := rtest.Resource(pbtenancy.PartitionType, "ap1").
		WithTenancy(resource.DefaultClusteredTenancy()).
		WithData(ts.T(), &pbtenancy.Partition{Description: "admin partition 1"}).
		Write(ts.T(), ts.client)

	// Wait for it to be accepted
	ts.waitForReconciliation(ap1.Id, common.ReasonAcceptedOK)

	// Verify partition finalizer added
	ap1 = ts.client.RequireResourceMeta(ts.T(), ap1.Id, resource.FinalizerKey, partition.StatusKey)

	// Verify default namespace created
	ns := ts.client.RequireResourceExists(ts.T(), &pbresource.ID{
		Name:    resource.DefaultNamespaceName,
		Type:    pbtenancy.NamespaceType,
		Tenancy: &pbresource.Tenancy{Partition: ap1.Id.Name},
	})

	// Add a partition scoped tenant to the partition
	rl1 := rtest.Resource(demo.TypeV1RecordLabel, "rl1").
		WithTenancy(&pbresource.Tenancy{Partition: ap1.Id.Name, PeerName: resource.DefaultPeerName}).
		WithData(ts.T(), &pbdemo.RecordLabel{Name: "rl1"}).
		Write(ts.T(), ts.client)

	// Delete the partition
	_, err := ts.client.Delete(ts.ctx, &pbresource.DeleteRequest{Id: ap1.Id})
	require.NoError(ts.T(), err)

	// Wait for the partition to be deleted
	ts.client.WaitForDeletion(ts.T(), ap1.Id)

	// Verify tenants deleted. Since we're not spinning up the namespace
	// controller in this test (yet), it shouldn't have any finalizers
	// and just be deleted immediately.
	ts.client.RequireResourceNotFound(ts.T(), ns.Id)
	ts.client.RequireResourceNotFound(ts.T(), rl1.Id)
}

func (ts *testSuite) TestController_DeleteBlockedByTenantsWithFinalizers() {
	// Create partition ap1
	ap1 := rtest.Resource(pbtenancy.PartitionType, "ap1").
		WithTenancy(resource.DefaultClusteredTenancy()).
		WithData(ts.T(), &pbtenancy.Partition{Description: "admin partition 1"}).
		Write(ts.T(), ts.client)

	// Wait for it to be accepted
	ts.waitForReconciliation(ap1.Id, common.ReasonAcceptedOK)

	// Add rl1 to partition
	_ = rtest.Resource(demo.TypeV1RecordLabel, "rl1").
		WithTenancy(&pbresource.Tenancy{Partition: ap1.Id.Name, PeerName: resource.DefaultPeerName}).
		WithData(ts.T(), &pbdemo.RecordLabel{Name: "rl1"}).
		Write(ts.T(), ts.client)

	// Add rl2 to partition with a finalizer so that is blocks partition deletion.
	rl2 := rtest.Resource(demo.TypeV1RecordLabel, "rl2").
		WithTenancy(&pbresource.Tenancy{Partition: ap1.Id.Name, PeerName: resource.DefaultPeerName}).
		WithData(ts.T(), &pbdemo.RecordLabel{Name: "rl2"}).
		WithMeta(resource.FinalizerKey, "finalizer2").
		Write(ts.T(), ts.client)

	// Delete the partition - this activates the controller logic to delete all tenants
	ts.client.Delete(ts.ctx, &pbresource.DeleteRequest{Id: ap1.Id})

	// Delete should be blocked by rl2 tenant with finalizer
	ts.client.WaitForStatusConditionAnyGen(ts.T(), ap1.Id, partition.StatusKey, &pbresource.Condition{
		Type:    common.ConditionDeleted,
		State:   pbresource.Condition_STATE_FALSE,
		Reason:  common.ReasonDeletionInProgress,
		Message: common.ErrStillHasTenants.Error(),
	})

	// Remove the finalizer on rl2 to unblock deletion of ap1
	rl2 = ts.client.RequireResourceExists(ts.T(), rl2.Id)
	resource.RemoveFinalizer(rl2, "finalizer2")
	_, err := ts.client.Write(ts.ctx, &pbresource.WriteRequest{Resource: rl2})
	require.NoError(ts.T(), err)

	// The final reconcile should delete rl2 since it was marked for deletion and
	// and has no finalizers. Given no more tenants, wait for partition to be deleted.
	ts.client.WaitForDeletion(ts.T(), ap1.Id)
}

func TestControllerSuite(t *testing.T) {
	suite.Run(t, new(testSuite))
}
