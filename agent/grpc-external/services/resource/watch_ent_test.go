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
	// Since this is a read op, the watchlist rpc is allowed and prints a warning even if the license check fails.
	testCases := map[string]struct {
		watchListRequest    *pbresource.WatchListRequest
		featureCheckReturns error
	}{
		"type registered with license feature and feature not allowed": {
			watchListRequest: &pbresource.WatchListRequest{
				Type:    pbtenancy.PartitionType,
				Tenancy: resource.DefaultClusteredTenancy(),
			},
			featureCheckReturns: fmt.Errorf("admin partition feature not allowed"),
		},
		"type registered with license feature and feature allowed": {
			watchListRequest: &pbresource.WatchListRequest{
				Type:    pbtenancy.PartitionType,
				Tenancy: resource.DefaultClusteredTenancy(),
			},
			featureCheckReturns: nil,
		},
		"type not registered with license feature skips feature check call": {
			watchListRequest: &pbresource.WatchListRequest{
				Type:    pbtenancy.NamespaceType,
				Tenancy: resource.DefaultPartitionedTenancy(),
			},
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

			reg, ok := builder.Registry().Resolve(tc.watchListRequest.Type)
			require.True(t, ok)

			if reg.LicenseFeatures != license.FeatureNone {
				// Only expect a call to FeatureCheck if the resource type is registered with a license feature.
				licenseManager.
					On("FeatureCheck", reg.LicenseFeatures, false, true).
					Return(tc.featureCheckReturns)
			}

			stream, err := client.WatchList(context.Background(), tc.watchListRequest)
			require.NoError(t, err)

			_, err = stream.Recv()
			require.NoError(t, err)
		})
	}
}
