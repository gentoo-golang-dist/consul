//go:build consulent
// +build consulent

package autoconf

import (
	"net/url"
	"testing"

	"github.com/hashicorp/consul/acl"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/connect"
)

func TestAutoEncrypt_generateCSR_Partitions(t *testing.T) {
	type testCase struct {
		name         string
		conf         *config.RuntimeConfig
		expectedURIs []*url.URL
	}

	run := func(t *testing.T, tc testCase) {
		ac := AutoConfig{config: tc.conf}

		csr, _, err := ac.generateCSR()
		require.NoError(t, err)

		request, err := connect.ParseCSR(csr)
		require.NoError(t, err)
		require.NotNil(t, request)

		require.Equal(t, tc.expectedURIs, request.URIs)
	}

	cases := []testCase{
		{
			name: "default partition is not encoded in URI",
			conf: &config.RuntimeConfig{
				Datacenter: "dc1",
				NodeName:   "test-node",
				EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
					Partition: acl.DefaultPartitionName,
				},
			},
			expectedURIs: []*url.URL{
				{
					Scheme: "spiffe",
					Host:   unknownTrustDomain,
					Path:   "/agent/client/dc/dc1/id/test-node",
				},
			},
		},
		{
			name: "empty partition is defaulted and not encoded in URI",
			conf: &config.RuntimeConfig{
				Datacenter: "dc1",
				NodeName:   "test-node",
			},
			expectedURIs: []*url.URL{
				{
					Scheme: "spiffe",
					Host:   unknownTrustDomain,
					Path:   "/agent/client/dc/dc1/id/test-node",
				},
			},
		},
		{
			name: "non-default partition is encoded in URI",
			conf: &config.RuntimeConfig{
				Datacenter:     "dc1",
				NodeName:       "test-node",
				AutoEncryptTLS: true,
				EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
					Partition: "foo",
				},
			},
			expectedURIs: []*url.URL{
				{
					Scheme: "spiffe",
					Host:   unknownTrustDomain,
					Path:   "/ap/foo/agent/client/dc/dc1/id/test-node",
				},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run(t, c)
		})
	}
}
