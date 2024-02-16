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
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func TestWatchList_LicenseFeature_Check(t *testing.T) {
	// Uses the partition type to test the license feature check.
	// Since watch is a read op, it is allowed and prints a warning even if the license check fails.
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

			stream, err := client.WatchList(context.Background(), &pbresource.WatchListRequest{Type: pbtenancy.PartitionType, Tenancy: resource.DefaultClusteredTenancy()})
			require.NoError(t, err)

			_, err = stream.Recv()
			require.NoError(t, err)
		})
	}
}
