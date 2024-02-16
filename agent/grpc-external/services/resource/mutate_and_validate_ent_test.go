//go:build consulent

package resource_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul-licensing/license"

	svc "github.com/hashicorp/consul/agent/grpc-external/services/resource"
	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func TestMutateAndValidate_LicenseFeature_Check(t *testing.T) {
	// Uses the partition type to test the license feature check,
	// Since this is a read op, it is allowed and prints a warning even if the license check fails.
	testCases := map[string]struct {
		featureCheckReturns error
	}{
		"feature not allowed by license": {
			featureCheckReturns: fmt.Errorf("admin partition feature not allowed"),
		},
		"feature allowed by license": {
			featureCheckReturns: nil,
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

			res := rtest.Resource(pbtenancy.PartitionType, "ap1").
				WithTenancy(resource.DefaultClusteredTenancy()).
				Build()

			_, err := client.MutateAndValidate(context.Background(), &pbresource.MutateAndValidateRequest{Resource: res})
			require.NoError(t, err)
		})
	}
}
