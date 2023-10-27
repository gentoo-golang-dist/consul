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
	config := svc.Config{
		TenancyBridge: tenancyBridge,
		UseV2Tenancy:  true,
	}
	resourceClient := svctest.RunResourceServiceWithConfig(ts.T(), config, tenancy.RegisterTypes)
	tenancyBridge.WithClient(resourceClient)
	ts.client = rtest.NewClient(resourceClient)
	ts.runtime = controller.Runtime{Client: resourceClient, Logger: testutil.Logger(ts.T())}
	ts.ctx = testutil.TestContext(ts.T())
	ts.ctl = &partition.Reconciler{}
}

func (ts *testSuite) TestReconcile_EnsuresDefaultNamespaceCreated() {
	ap1 := rtest.Resource(pbtenancy.PartitionType, "ap1").Write(ts.T(), ts.client)
	err := ts.ctl.Reconcile(context.Background(), ts.runtime, controller.Request{
		ID: ap1.Id,
	})
	require.NoError(ts.T(), err)

	// Verify default namespace created automatically.
	ts.client.RequireResourceExists(ts.T(),
		rtest.Resource(pbtenancy.NamespaceType, resource.DefaultNamespaceName).
			WithTenancy(&pbresource.Tenancy{Partition: ap1.Id.Name}).
			ID(),
	)

	// Verify partition status
	ap1 = ts.client.RequireStatusCondition(ts.T(), ap1.Id, partition.StatusKey,
		&pbresource.Condition{
			Type:   partition.ConditionAccepted,
			State:  pbresource.Condition_STATE_TRUE,
			Reason: partition.AcceptedOKReason,
		},
	)

	// Reconcile again - should be a no-op
	err = ts.ctl.Reconcile(context.Background(), ts.runtime, controller.Request{
		ID: ap1.Id,
	})
	require.NoError(ts.T(), err)

	// Verify no additional writes made to partition
	ts.client.RequireVersionUnchanged(ts.T(), ap1.Id, ap1.Version)
}

func (ts *testSuite) TestReconcile_PartitionNotFound_Returns_Nil() {
	ap1 := rtest.Resource(pbtenancy.PartitionType, "ap1").Build()
	err := ts.ctl.Reconcile(context.Background(), ts.runtime, controller.Request{
		ID: ap1.Id,
	})
	require.NoError(ts.T(), err)
}

func TestControllerSuite(t *testing.T) {
	suite.Run(t, new(testSuite))
}
