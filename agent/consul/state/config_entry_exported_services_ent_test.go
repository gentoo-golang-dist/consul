//go:build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbconfigentry"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/go-memdb"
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
		"multiple sameness groups in non-default partition": {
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
					IncludeLocal:   true,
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
							{Partition: "foo"},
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

func TestStore_prepareExportedServicesResponse(t *testing.T) {

	exportedServices := []structs.ExportedService{
		{
			Name:      "db",
			Namespace: "ns1",
			Consumers: []structs.ServiceConsumer{
				{
					Peer: "west",
				},
				{
					Peer: "east",
				},
				{
					Partition: "part1",
				},
				{
					Partition: "part2",
				},
			},
		},
		{
			Name:      "web",
			Namespace: "default",
			Consumers: []structs.ServiceConsumer{
				{
					Peer: "peer-a",
				},
				{
					Peer: "peer-b",
				},
			},
		},
		{
			Name:      "backend",
			Namespace: "ns",
			Consumers: []structs.ServiceConsumer{
				{
					Partition: "part1",
				},
			},
		},
	}

	resp := prepareExportedServicesResponse(exportedServices, acl.DefaultEnterpriseMeta())

	expected := []*pbconfigentry.ResolvedExportedService{
		{
			Service: "db",
			EnterpriseMeta: &pbcommon.EnterpriseMeta{
				Partition: "default",
				Namespace: "ns1",
			},
			Consumers: &pbconfigentry.Consumers{
				Peers:      []string{"east", "west"},
				Partitions: []string{"part1", "part2"},
			},
		},
		{
			Service: "web",
			EnterpriseMeta: &pbcommon.EnterpriseMeta{
				Partition: "default",
				Namespace: "default",
			},
			Consumers: &pbconfigentry.Consumers{
				Peers:      []string{"peer-a", "peer-b"},
				Partitions: []string{},
			},
		},
		{
			Service: "backend",
			EnterpriseMeta: &pbcommon.EnterpriseMeta{
				Partition: "default",
				Namespace: "ns",
			},
			Consumers: &pbconfigentry.Consumers{
				Peers:      []string{},
				Partitions: []string{"part1"},
			},
		},
	}

	require.Equal(t, expected, resp)
}

func TestStore_ResolvedExportingServices(t *testing.T) {
	s := NewStateStore(nil)
	var c indexCounter

	{
		require.NoError(t, s.EnsureNode(c.Next(), &structs.Node{
			Node: "foo", Address: "127.0.0.1",
		}))

		require.NoError(t, s.EnsureService(c.Next(), "foo", &structs.NodeService{
			ID: "db", Service: "db", Port: 5000,
		}))

		require.NoError(t, s.EnsureService(c.Next(), "foo", &structs.NodeService{
			ID: "cache", Service: "cache", Port: 5000, EnterpriseMeta: acl.EnterpriseMeta{Partition: "default", Namespace: "ns1"},
		}))

		entry := &structs.ExportedServicesConfigEntry{
			Name: "default",
			Services: []structs.ExportedService{
				{
					Name: "db",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
						{
							Peer: "west",
						},
						{
							Partition: "part1",
						},
					},
				},
				{
					Name:      "cache",
					Namespace: "ns1",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "east",
						},
						{
							Partition: "part1",
						},
						{
							Partition: "part2",
						},
					},
				},
			},
		}
		err := s.EnsureConfigEntry(c.Next(), entry)
		require.NoError(t, err)

		// Adding services to check wildcard config later on

		require.NoError(t, s.EnsureService(c.Next(), "foo", &structs.NodeService{
			ID: "frontend", Service: "frontend", Port: 5000,
		}))

		require.NoError(t, s.EnsureService(c.Next(), "foo", &structs.NodeService{
			ID: "backend", Service: "backend", Port: 5000,
		}))

		// The consul service should never be exported.
		require.NoError(t, s.EnsureService(c.Next(), "foo", &structs.NodeService{
			ID: structs.ConsulServiceID, Service: structs.ConsulServiceName, Port: 8000,
		}))

	}

	type testCase struct {
		expect []*pbconfigentry.ResolvedExportedService
		idx    uint64
	}

	run := func(t *testing.T, tc testCase) {
		ws := memdb.NewWatchSet()
		defaultMeta := structs.DefaultEnterpriseMetaInDefaultPartition()
		idx, services, err := s.ResolvedExportedServices(ws, defaultMeta)
		require.NoError(t, err)
		require.Equal(t, tc.idx, idx)
		require.Equal(t, tc.expect, services)
	}

	t.Run("only exported services are included", func(t *testing.T) {
		tc := testCase{
			expect: []*pbconfigentry.ResolvedExportedService{
				{
					Service: "cache",
					EnterpriseMeta: &pbcommon.EnterpriseMeta{
						Partition: "default",
						Namespace: "ns1",
					},
					Consumers: &pbconfigentry.Consumers{
						Peers:      []string{"east"},
						Partitions: []string{"part1", "part2"},
					},
				},
				{
					Service: "db",
					EnterpriseMeta: &pbcommon.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					Consumers: &pbconfigentry.Consumers{
						Peers:      []string{"east", "west"},
						Partitions: []string{"part1"},
					},
				},
			},
			idx: 4,
		}

		run(t, tc)
	})

	t.Run("wild card includes all services", func(t *testing.T) {
		entry := &structs.ExportedServicesConfigEntry{
			Name: "default",
			Services: []structs.ExportedService{
				{
					Name:      "*",
					Namespace: "*",
					Consumers: []structs.ServiceConsumer{
						{Peer: "west"},
						{Partition: "part1"},
					},
				},
			},
		}

		err := s.EnsureConfigEntry(c.Next(), entry)
		require.NoError(t, err)

		tc := testCase{
			expect: []*pbconfigentry.ResolvedExportedService{
				{
					Service: "backend",
					EnterpriseMeta: &pbcommon.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					Consumers: &pbconfigentry.Consumers{
						Peers:      []string{"west"},
						Partitions: []string{"part1"},
					},
				},
				{
					Service: "cache",
					EnterpriseMeta: &pbcommon.EnterpriseMeta{
						Partition: "default",
						Namespace: "ns1",
					},
					Consumers: &pbconfigentry.Consumers{
						Peers:      []string{"west"},
						Partitions: []string{"part1"},
					},
				},
				{
					Service: "db",
					EnterpriseMeta: &pbcommon.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					Consumers: &pbconfigentry.Consumers{
						Peers:      []string{"west"},
						Partitions: []string{"part1"},
					},
				},
				{
					Service: "frontend",
					EnterpriseMeta: &pbcommon.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					Consumers: &pbconfigentry.Consumers{
						Peers:      []string{"west"},
						Partitions: []string{"part1"},
					},
				},
			},
			idx: c.Last(),
		}

		run(t, tc)
	})

	t.Run("deleting the config entry clears the services", func(t *testing.T) {
		defaultMeta := structs.DefaultEnterpriseMetaInDefaultPartition()
		err := s.DeleteConfigEntry(c.Next(), structs.ExportedServices, "default", nil)
		require.NoError(t, err)

		idx, result, err := s.ResolvedExportedServices(nil, defaultMeta)
		require.NoError(t, err)
		require.Equal(t, c.Last(), idx)
		require.Nil(t, result)
	})
}
