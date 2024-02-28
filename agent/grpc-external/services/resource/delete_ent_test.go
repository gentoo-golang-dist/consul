//go:build consulent

package resource_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul-licensing/license"

	svc "github.com/hashicorp/consul/agent/grpc-external/services/resource"
	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func TestDelete_BlockDeleteDefaultPartition(t *testing.T) {
	client := svctest.NewResourceServiceBuilder().WithV2Tenancy(true).Run(t)

	id := &pbresource.ID{
		Name:    resource.DefaultPartitionName,
		Type:    pbtenancy.PartitionType,
		Tenancy: &pbresource.Tenancy{},
	}
	_, err := client.Delete(context.Background(), &pbresource.DeleteRequest{Id: id})
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument.String(), status.Code(err).String())
	require.ErrorContains(t, err, "cannot delete default partition")
}

func TestDelete_LicenseFeature_Check(t *testing.T) {
	testCases := map[string]struct {
		resourceId          *pbresource.ID
		featureCheckReturns error
		expectFail          bool
		expectedErrorCode   codes.Code
	}{
		"type registered with license feature and feature not allowed": {
			resourceId: rtest.Resource(pbtenancy.PartitionType, "ap1").
				WithTenancy(resource.DefaultClusteredTenancy()).
				ID(),
			featureCheckReturns: fmt.Errorf("admin partition feature not allowed"),
			expectFail:          true,
			expectedErrorCode:   codes.PermissionDenied,
		},
		"type registered with license feature and feature allowed": {
			resourceId: rtest.Resource(pbtenancy.PartitionType, "ap1").
				WithTenancy(resource.DefaultClusteredTenancy()).
				ID(),
			featureCheckReturns: nil,
			expectFail:          false, // delete is idempotent
		},
		"type not registered with license feature skips feature check call": {
			resourceId: rtest.Resource(pbtenancy.NamespaceType, "ns1").
				WithTenancy(resource.DefaultPartitionedTenancy()).
				ID(),
			expectFail: false, // delete is idempotent
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			licenseManager := svc.NewMockLicenseManager(t)
			builder := svctest.NewResourceServiceBuilder()
			client := builder.
				WithV2Tenancy(true).
				WithLicenseManager(licenseManager).
				Run(t)

			reg, ok := builder.Registry().Resolve(tc.resourceId.Type)
			require.True(t, ok)

			if reg.LicenseFeatures != license.FeatureNone {
				// Only expect a call to FeatureCheck if the resource type is registered with a license feature.
				licenseManager.
					On("FeatureCheck", reg.LicenseFeatures, false, true).
					Return(tc.featureCheckReturns)
			}

			_, err := client.Delete(context.Background(), &pbresource.DeleteRequest{Id: tc.resourceId})
			if tc.expectFail {
				require.Error(t, err)
				require.Equal(t, tc.expectedErrorCode.String(), status.Code(err).String())
			} else {
				require.NoError(t, err)
			}
		})
	}
}
