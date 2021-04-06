// +build consulent

package structs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClusterConfigEntry_Normalize_Namespaces(t *testing.T) {
	cases := []struct {
		name     string
		entry    ClusterConfigEntry
		expected ClusterConfigEntry
	}{
		{
			name: "empty namespace defaults to default namespace",
			entry: ClusterConfigEntry{
				Kind: "cluster",
				Name: "cluster",
			},
			expected: ClusterConfigEntry{
				Kind:           "cluster",
				Name:           "cluster",
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "missing kind is inferred",
			entry: ClusterConfigEntry{
				Name: "cluster",
			},
			expected: ClusterConfigEntry{
				Kind:           "cluster",
				Name:           "cluster",
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "incorrect kind is fixed",
			entry: ClusterConfigEntry{
				Kind: "wrong",
				Name: "cluster",
			},
			expected: ClusterConfigEntry{
				Kind:           "cluster",
				Name:           "cluster",
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "missing name is inferred",
			entry: ClusterConfigEntry{
				Kind: "cluster",
			},
			expected: ClusterConfigEntry{
				Kind:           "cluster",
				Name:           "cluster",
				EnterpriseMeta: *DefaultEnterpriseMeta(),
			},
		},
		{
			name: "incorrect name is fixed",
			entry: ClusterConfigEntry{
				Kind: "cluster",
				Name: "wrong",
			},
			expected: ClusterConfigEntry{
				Kind:           "cluster",
				Name:           "cluster",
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

func TestClusterConfigEntry_Validate_Namespaces(t *testing.T) {
	cases := []struct {
		name      string
		entry     ClusterConfigEntry
		expectErr string
	}{
		{
			name: "name is wrong",
			entry: ClusterConfigEntry{
				Kind: "cluster",
				Name: "wrong",
			},
			expectErr: `invalid name ("wrong"), only "cluster" is supported`,
		},
		{
			name: "namespace is wrong",
			entry: ClusterConfigEntry{
				Kind:           "cluster",
				Name:           "cluster",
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
