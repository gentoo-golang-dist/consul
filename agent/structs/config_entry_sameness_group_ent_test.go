//go:build consulent
// +build consulent

package structs

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/stretchr/testify/require"
)

func TestSamenessGroupConfigEntry_Validate_Enterprise(t *testing.T) {
	cases := []struct {
		name      string
		entry     SamenessGroupConfigEntry
		expectErr string
	}{
		{
			name: "valid data",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("p2", ""),
				Members: []SamenessGroupMember{
					{Peer: "peer2"},
					{Partition: "p2"},
				},
			},
		},
		{
			name: "name must be defined",
			entry: SamenessGroupConfigEntry{
				Name: "",
			},
			expectErr: `must have a name defined`,
		},
		{
			name: "namespace must be default",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "not-default"},
			},
			expectErr: `must reside in the default namespace`,
		},
		{
			name: "member cannot define both peer and partition",
			entry: SamenessGroupConfigEntry{
				Name:    "sg1",
				Members: []SamenessGroupMember{{Peer: "peer1", Partition: "dc1"}},
			},
			expectErr: `cannot specify both partition and peer`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.entry.Validate()
			if tc.expectErr != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tc.expectErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
