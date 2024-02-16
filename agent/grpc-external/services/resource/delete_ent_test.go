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
	// Use the partition type to test the license feature check
	testCases := map[string]struct {
		featureCheckReturns error
		expectedErrorCode   codes.Code
	}{
		"feature not allowed by license": {
			featureCheckReturns: fmt.Errorf("admin partition feature not allowed"),
			expectedErrorCode:   codes.PermissionDenied,
		},
		"feature allowed by license": {
			featureCheckReturns: nil,
			expectedErrorCode:   codes.OK,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			licenseManager := svc.NewMockLicenseManager(t)
			licenseManager.
				On("FeatureCheck", license.FeatureAdminPartitions, false, true).
				Return(tc.featureCheckReturns)

			client := svctest.NewResourceServiceBuilder().
				WithV2Tenancy(true).
				WithLicenseManager(licenseManager).
				Run(t)

			id := rtest.Resource(pbtenancy.PartitionType, "ap1").ID()
			_, err := client.Delete(context.Background(), &pbresource.DeleteRequest{Id: id})

			if tc.expectedErrorCode == codes.OK {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.Equal(t, tc.expectedErrorCode.String(), status.Code(err).String())
			}
		})
	}
}
