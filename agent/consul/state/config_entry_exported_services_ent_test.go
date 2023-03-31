//go:build consulent
// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/stretchr/testify/require"
)

func TestStore_Enterprise_GetSimplifiedServiceExports(t *testing.T) {

	tests := map[string]struct {
		partition      string
		exports        *structs.ExportedServicesConfigEntry
		samenessGroups []*structs.SamenessGroupConfigEntry
		expect         *SimplifiedExportedServices
		expectIdx      uint64
	}{
		"no data": {},
		"no exports": {
			samenessGroups: []*structs.SamenessGroupConfigEntry{
				{
					Name:           "sg1",
					EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
					Members: []structs.SamenessGroupMember{
						{Peer: "pe1"},
					},
				},
			},
			expectIdx: 1,
		},
		"missing sameness groups": {
			exports: &structs.ExportedServicesConfigEntry{
				Name: acl.DefaultPartitionName,
				Services: []structs.ExportedService{
					{
						Name:      "s1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "pa1"},
							{SamenessGroup: "sg1"},
							{Peer: "pe1"},
						},
					},
				},
			},
			expectIdx: 1,
			expect: &SimplifiedExportedServices{
				Name: acl.DefaultPartitionName,
				Services: []structs.ExportedService{
					{
						Name:      "s1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "pa1"},
							{Peer: "pe1"},
						},
					},
				},
				RaftIndex: structs.RaftIndex{
					CreateIndex: 1,
					ModifyIndex: 1,
				},
			},
		},
		"one sameness group": {
			exports: &structs.ExportedServicesConfigEntry{
				Name: acl.DefaultPartitionName,
				Services: []structs.ExportedService{
					{
						Name:      "s1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "pa1"},
							{SamenessGroup: "sg1"},
						},
					},
				},
			},
			samenessGroups: []*structs.SamenessGroupConfigEntry{
				{
					Name:           "sg1",
					EnterpriseMeta: *acl.DefaultEnterpriseMeta(),
					Members: []structs.SamenessGroupMember{
						{Peer: "pe1"},
						{Partition: "pa1"},
					},
				},
			},
			expectIdx: 2,
			expect: &SimplifiedExportedServices{
				Name: acl.DefaultPartitionName,
				Services: []structs.ExportedService{
					{
						Name:      "s1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{Partition: "pa1"},
							{Peer: "pe1"},
						},
					},
				},
				RaftIndex: structs.RaftIndex{
					CreateIndex: 2,
					ModifyIndex: 2,
				},
			},
		},
		"multiple sameness groups with overlapping members in non-default partition": {
			partition: "foo",
			exports: &structs.ExportedServicesConfigEntry{
				Name:           "foo",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("foo", ""),
				Services: []structs.ExportedService{
					{
						Name:      "s1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{SamenessGroup: "sg1"},
							{SamenessGroup: "sg2"},
						},
					},
					{
						Name:      "s2",
						Namespace: "ns2",
						Consumers: []structs.ServiceConsumer{
							{SamenessGroup: "sg2"},
						},
					},
				},
			},
			samenessGroups: []*structs.SamenessGroupConfigEntry{
				{
					Name:           "sg1",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("foo", ""),
					Members: []structs.SamenessGroupMember{
						{Peer: "pe1"},
						{Partition: "pa1"},
					},
				},
				{
					Name:           "sg2",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("foo", ""),
					Members: []structs.SamenessGroupMember{
						{Peer: "pe2"},
						{Peer: "pe1"},
						{Partition: "pa2"},
					},
				},
			},
			expectIdx: 4,
			expect: &SimplifiedExportedServices{
				Name:           "foo",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("foo", ""),
				Services: []structs.ExportedService{
					{
						Name:      "s1",
						Namespace: "ns1",
						Consumers: []structs.ServiceConsumer{
							{Peer: "pe1"},
							{Partition: "pa1"},
							{Peer: "pe2"},
							{Partition: "pa2"},
						},
					},
					{
						Name:      "s2",
						Namespace: "ns2",
						Consumers: []structs.ServiceConsumer{
							{Peer: "pe2"},
							{Peer: "pe1"},
							{Partition: "pa2"},
						},
					},
				},
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var lastIdx uint64
			s := testConfigStateStore(t)
			if tc.partition != "" {
				lastIdx++
				require.NoError(t, s.PartitionWrite(lastIdx, &pbpartition.Partition{Name: tc.partition}))
			}
			if tc.exports != nil {
				lastIdx++
				require.NoError(t, s.EnsureConfigEntry(lastIdx, tc.exports))
			}
			for _, sg := range tc.samenessGroups {
				lastIdx++
				require.NoError(t, s.EnsureConfigEntry(lastIdx, sg))
			}
			idx, got, err := s.GetSimplifiedExportedServices(nil, acl.NewEnterpriseMetaWithPartition(tc.partition, ""))
			require.NoError(t, err)
			require.Equal(t, tc.expect, got)
			require.Equal(t, tc.expectIdx, idx)
		})
	}
}
