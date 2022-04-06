//go:build consulent
// +build consulent

package structs

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

func TestMeshConfigEntry_Normalize_Namespaces(t *testing.T) {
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
			require.NoError(t, err)
			require.Equal(t, tc.expected, tc.entry)
		})
	}
}

func TestMeshConfigEntry_Validate_Namespaces(t *testing.T) {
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
