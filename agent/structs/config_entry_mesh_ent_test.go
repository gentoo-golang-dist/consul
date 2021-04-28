// +build consulent

package structs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMeshConfigEntry_Normalize_Namespaces(t *testing.T) {
	cases := []struct {
		name     string
		entry    MeshConfigEntry
		expected MeshConfigEntry
	}{
		{
			name: "empty namespace defaults to default namespace",
			entry: MeshConfigEntry{
				Kind: MeshConfig,
				Name: MeshConfigMesh,
			},
			expected: MeshConfigEntry{
				Kind:           MeshConfig,
				Name:           MeshConfigMesh,
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "missing kind is inferred",
			entry: MeshConfigEntry{
				Name: MeshConfigMesh,
			},
			expected: MeshConfigEntry{
				Kind:           MeshConfig,
				Name:           MeshConfigMesh,
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "incorrect kind is fixed",
			entry: MeshConfigEntry{
				Kind: "wrong",
				Name: MeshConfigMesh,
			},
			expected: MeshConfigEntry{
				Kind:           MeshConfig,
				Name:           MeshConfigMesh,
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "missing name is inferred",
			entry: MeshConfigEntry{
				Kind: MeshConfig,
			},
			expected: MeshConfigEntry{
				Kind:           MeshConfig,
				Name:           MeshConfigMesh,
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "incorrect name is fixed",
			entry: MeshConfigEntry{
				Kind: MeshConfig,
				Name: "wrong",
			},
			expected: MeshConfigEntry{
				Kind:           MeshConfig,
				Name:           MeshConfigMesh,
				EnterpriseMeta: *DefaultEnterpriseMeta(),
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
			name: "name is wrong",
			entry: MeshConfigEntry{
				Kind: MeshConfig,
				Name: "wrong",
			},
			expectErr: `invalid name ("wrong"), only "mesh" is supported`,
		},
		{
			name: "namespace is wrong",
			entry: MeshConfigEntry{
				Kind:           MeshConfig,
				Name:           MeshConfigMesh,
				EnterpriseMeta: EnterpriseMeta{Namespace: "custom"},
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
