//go:build consulent

package discovery

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/config"
	mockpbresource "github.com/hashicorp/consul/grpcmocks/proto-public/pbresource"
	"github.com/hashicorp/consul/sdk/testutil"
)

func Test_NormalizeRequest(t *testing.T) {

	testCases := []struct {
		name     string
		request  *QueryPayload
		expected *QueryPayload
	}{
		{
			name: "NormalizeRequest with no partition",
			request: &QueryPayload{
				Name:    "foo",
				Tenancy: QueryTenancy{},
			},
			expected: &QueryPayload{
				Name: "foo",
				Tenancy: QueryTenancy{
					Partition: "agent-partition",
				},
			},
		},
		{
			name: "NormalizeRequest with a request partition",
			request: &QueryPayload{
				Name: "foo",
				Tenancy: QueryTenancy{
					Partition: "test-partition",
				},
			},
			expected: &QueryPayload{
				Name: "foo",
				Tenancy: QueryTenancy{
					Partition: "test-partition",
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			logger := testutil.Logger(t)

			client := mockpbresource.NewResourceServiceClient(t)

			rc := &config.RuntimeConfig{
				EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
					Partition: "agent-partition", // ENT only
				},
			}

			df := NewV2DataFetcher(rc, client, logger)

			df.NormalizeRequest(tc.request)
			require.Equal(t, tc.expected, tc.request)
		})
	}

}
