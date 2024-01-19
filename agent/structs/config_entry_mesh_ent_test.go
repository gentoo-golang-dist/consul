//go:build consulent

package structs

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

func TestMeshConfigEntry_Normalize_Enterprise(t *testing.T) {
	cases := []struct {
		name     string
		entry    MeshConfigEntry
		expected MeshConfigEntry
	}{
		{
			name:  "empty namespace defaults to default namespace",
			entry: MeshConfigEntry{},
			expected: MeshConfigEntry{
				EnterpriseMeta: *DefaultEnterpriseMetaInDefaultPartition(),
			},
		},
	}

	for _, test := range cases {
		// We explicitly copy the variable for the range statement so that can run
		// tests in parallel.
		tc := test
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.entry.Normalize()
			tc.expected.SetHash(tc.entry.GetHash())
			require.NoError(t, err)
			require.Equal(t, tc.expected, tc.entry)
		})
	}
}

func TestMeshConfigEntry_Validate_Enterprise(t *testing.T) {
	cases := []struct {
		name      string
		entry     MeshConfigEntry
		expectErr string
	}{
		{
			name: "namespace is wrong",
			entry: MeshConfigEntry{
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "custom"},
			},
			expectErr: `invalid namespace "custom", cluster can only be set globally through the default namespace`,
		},
		{
			name: "invalid partition for peering over mesh gateways",
			entry: MeshConfigEntry{
				Peering:        &PeeringMeshConfig{PeerThroughMeshGateways: true},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "custom"},
			},
			expectErr: `invalid partition "custom", enabling "PeerThroughMeshGateways" can only be enabled in the default partition`,
		},
		{
			name: "valid partition for peering over mesh gateways",
			entry: MeshConfigEntry{
				Peering:        &PeeringMeshConfig{PeerThroughMeshGateways: true},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: acl.DefaultPartitionName},
			},
		},
	}

	for _, test := range cases {
		// We explicitly copy the variable for the range statement so that can run
		// tests in parallel.
		tc := test
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.entry.Validate()
			if tc.expectErr != "" {
				require.Error(t, err)
				requireContainsLower(t, err.Error(), tc.expectErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
