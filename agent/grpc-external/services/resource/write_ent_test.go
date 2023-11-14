//go:build consulent

package resource_test

import (
	"testing"

	svc "github.com/hashicorp/consul/agent/grpc-external/services/resource"
	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/resource/demo"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/internal/tenancy"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	pbdemo "github.com/hashicorp/consul/proto/private/pbdemo/v1"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
)

// Partition specific tests for the Write endpoint

func TestWrite_Of_Tenant_When_PartitionMarkedForDeletion(t *testing.T) {
	type testCase struct {
		modFn       func(res *pbresource.Resource)
		errContains string
	}

	testCases := map[string]testCase{
		"no-op tenant write fails": {
			modFn:       func(res *pbresource.Resource) {},
			errContains: "tenancy marked for deletion",
		},
		"simple tenant write fails": {
			modFn: func(res *pbresource.Resource) {
				var err error
				res.Data, err = anypb.New(&pbdemo.RecordLabel{Name: "Mute"})
				require.NoError(t, err)
			},
			errContains: "tenancy marked for deletion",
		},
		"removing tenant finalizer successful": {
			modFn: func(res *pbresource.Resource) {
				resource.RemoveFinalizer(res, "finalizer2")
			},
		},
		"adding tenant finalizer fails": {
			modFn: func(res *pbresource.Resource) {
				resource.AddFinalizer(res, "finalizer3")
			},
			errContains: "tenancy marked for deletion",
		},
		"adding tenant metadata fails": {
			modFn: func(res *pbresource.Resource) {
				res.Metadata["key2"] = "value2"
			},
			errContains: "tenancy marked for deletion",
		},
		"removing tenant metadata fails": {
			modFn: func(res *pbresource.Resource) {
				delete(res.Metadata, "key1")
			},
			errContains: "tenancy marked for deletion",
		},
		"changing tenant metadata fails": {
			modFn: func(res *pbresource.Resource) {
				res.Metadata["key1"] = "value2"
			},
			errContains: "tenancy marked for deletion",
		},
	}

	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			registry := resource.NewRegistry()
			tenancyBridge := tenancy.NewV2TenancyBridge()
			config := svc.Config{TenancyBridge: tenancyBridge, Registry: registry, UseV2Tenancy: true}
			resourceClient := svctest.RunResourceServiceWithConfig(t, config, tenancy.RegisterTypes, demo.RegisterTypes)
			tenancyBridge.WithClient(resourceClient)
			client := rtest.NewClient(resourceClient)
			ctx := testutil.TestContext(t)

			// Create a partition
			ap1 := rtest.Resource(pbtenancy.PartitionType, "ap1").
				WithTenancy(resource.DefaultClusteredTenancy()).
				WithMeta(resource.FinalizerKey, "finalizer1").
				Write(t, client)

			// Create a resource
			rl1 := rtest.Resource(demo.TypeV1RecordLabel, "sire").
				WithTenancy(&pbresource.Tenancy{Partition: ap1.Id.Name}).
				WithData(t, &pbdemo.RecordLabel{Name: "Sire"}).
				WithMeta(resource.FinalizerKey, "finalizer2").
				WithMeta("key1", "value1").
				Write(t, client)

			// Mark the partition for deletion
			_, err := client.Delete(ctx, &pbresource.DeleteRequest{Id: ap1.Id})
			require.NoError(t, err)

			// Verify partition marked for deletion
			readRsp, err := client.Read(ctx, &pbresource.ReadRequest{Id: ap1.Id})
			require.NoError(t, err)
			require.True(t, resource.IsMarkedForDeletion(readRsp.Resource))
			require.True(t, resource.HasFinalizers(readRsp.Resource))

			// Apply testcase to resource in partition
			tc.modFn(rl1)

			// Write the resource in a partition marked for deletion
			_, err = client.Write(ctx, &pbresource.WriteRequest{Resource: rl1})
			if tc.errContains == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.Equal(t, codes.InvalidArgument.String(), status.Code(err).String())
				require.ErrorContains(t, err, tc.errContains)
			}
		})
	}
}
