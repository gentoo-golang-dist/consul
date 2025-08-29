//go:build consulent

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
			name: "must have at least one member",
			entry: SamenessGroupConfigEntry{
				Name: "Blah",
			},
			expectErr: `sameness groups must have at least one member`,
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
		{
			name: "the local partition can be include in members",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah"},
				Members:        []SamenessGroupMember{{Partition: "blah"}},
			},
		},
		{
			name: "the local partition can be include with include local",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah"},
				IncludeLocal:   true,
				Members:        []SamenessGroupMember{},
			},
		},
		{
			name: "the local default partition isn't included",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: ""},
				Members: []SamenessGroupMember{
					{Peer: "test"},
					{Partition: "thingy"},
				},
			},
			expectErr: "the local partition must be a member of sameness groups",
		},
		{
			name: "the local non-default partition isn't included",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah"},
				Members: []SamenessGroupMember{
					{Peer: "test"},
					{Partition: "thingy"},
				},
			},
			expectErr: "the local partition must be a member of sameness groups",
		},
		{
			name: "repeated members aren't allowed",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah"},
				Members: []SamenessGroupMember{
					{Peer: "test"},
					{Peer: "thingy"},
				},
			},
			expectErr: "the local partition must be a member of sameness groups",
		},
		{
			name: "include local and member isn't allowed",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah"},
				IncludeLocal:   true,
				Members: []SamenessGroupMember{
					{Partition: "blah"},
				},
			},
			expectErr: "sameness group members must be unique",
		},
		{
			name: "peer and partition cannot be unset",
			entry: SamenessGroupConfigEntry{
				Name:           "sg1",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "blah"},
				IncludeLocal:   true,
				Members: []SamenessGroupMember{
					{},
				},
			},
			expectErr: "sameness group members must specify either partition or peer",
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

func TestSamenessGroupConfigEntry_ToQueryFailoverTargets(t *testing.T) {
	cases := map[string]struct {
		sg        *SamenessGroupConfigEntry
		expect    []QueryFailoverTarget
		namespace string
	}{
		"nil-group": {
			namespace: "ns1",
			sg:        nil,
			expect:    nil,
		},
		"no-members": {
			namespace: "ns1",
			sg:        &SamenessGroupConfigEntry{},
			expect:    []QueryFailoverTarget{},
		},
		"include-local": {
			namespace: "ns1",
			sg: &SamenessGroupConfigEntry{
				Name:           "some-sg",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "default"),
				IncludeLocal:   true,
				Members: []SamenessGroupMember{
					{Partition: "ap2"},
					{Peer: "peer1"},
				},
			},
			expect: []QueryFailoverTarget{
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1")},
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap2", "ns1")},
				{Peer: "peer1", EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1")},
			},
		},
		"mixed-members": {
			namespace: "ns1",
			sg: &SamenessGroupConfigEntry{
				Name:           "some-sg",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "default"),
				Members: []SamenessGroupMember{
					{Partition: "ap1"},
					{Partition: "ap2"},
					{Peer: "peer1"},
					{Peer: "peer2"},
					{Partition: "ap3"},
					{Peer: "peer3"},
				},
			},
			expect: []QueryFailoverTarget{
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1")},
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap2", "ns1")},
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1"), Peer: "peer1"},
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1"), Peer: "peer2"},
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap3", "ns1")},
				{EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1"), Peer: "peer3"},
			},
		},
	}
	for tn, tc := range cases {
		t.Run(tn, func(t *testing.T) {
			require.Equal(t, tc.expect, tc.sg.ToQueryFailoverTargets(tc.namespace))
		})
	}
}
