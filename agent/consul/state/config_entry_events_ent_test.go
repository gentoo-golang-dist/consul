//go:build consulent
// +build consulent

package state

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func TestMeshConfigSnapshot_Enterprise(t *testing.T) {
	const index uint64 = 123

	store := testStateStore(t)

	partition1 := &pbpartition.Partition{Name: "partition-1"}
	partition2 := &pbpartition.Partition{Name: "partition-2"}
	require.NoError(t, store.PartitionWrite(index, partition1))
	require.NoError(t, store.PartitionWrite(index, partition2))

	entry1 := &structs.MeshConfigEntry{
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition1.Name, acl.DefaultNamespaceName),
	}
	entry2 := &structs.MeshConfigEntry{
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition2.Name, acl.DefaultNamespaceName),
	}
	require.NoError(t, store.EnsureConfigEntry(index, entry1))
	require.NoError(t, store.EnsureConfigEntry(index, entry2))

	testCases := map[string]struct {
		subject   stream.Subject
		numEvents int
	}{
		"named entry and partition": {
			subject: EventSubjectConfigEntry{
				Name:           structs.MeshConfigMesh,
				EnterpriseMeta: &acl.EnterpriseMeta{Partition: partition1.Name},
			},
			numEvents: 1,
		},
		"wildcard": {
			subject:   stream.SubjectWildcard,
			numEvents: 2,
		},
	}
	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			buf := &snapshotAppender{}

			idx, err := store.MeshConfigSnapshot(stream.SubscribeRequest{Subject: tc.subject}, buf)
			require.NoError(t, err)
			require.Equal(t, index, idx)

			require.Len(t, buf.events, 1)
			require.Len(t, buf.events[0], tc.numEvents)
		})
	}
}

func TestServiceResolverSnapshot_Enterprise(t *testing.T) {
	const index uint64 = 123

	store := testStateStore(t)

	partition1 := &pbpartition.Partition{Name: "partition-1"}
	partition2 := &pbpartition.Partition{Name: "partition-2"}
	require.NoError(t, store.PartitionWrite(index, partition1))
	require.NoError(t, store.PartitionWrite(index, partition2))

	entry1 := &structs.ServiceResolverConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition1.Name, acl.DefaultNamespaceName),
	}
	entry2 := &structs.ServiceResolverConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition2.Name, acl.DefaultNamespaceName),
	}
	require.NoError(t, store.EnsureConfigEntry(index, entry1))
	require.NoError(t, store.EnsureConfigEntry(index, entry2))

	testCases := map[string]struct {
		subject   stream.Subject
		numEvents int
	}{
		"named entry and partition": {
			subject: EventSubjectConfigEntry{
				Name:           "web",
				EnterpriseMeta: &acl.EnterpriseMeta{Partition: partition1.Name},
			},
			numEvents: 1,
		},
		"wildcard": {
			subject:   stream.SubjectWildcard,
			numEvents: 2,
		},
	}
	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			buf := &snapshotAppender{}

			idx, err := store.ServiceResolverSnapshot(stream.SubscribeRequest{Subject: tc.subject}, buf)
			require.NoError(t, err)
			require.Equal(t, index, idx)

			require.Len(t, buf.events, 1)
			require.Len(t, buf.events[0], tc.numEvents)
		})
	}
}

func TestIngressGatewaySnapshot_Enterprise(t *testing.T) {
	const index uint64 = 123

	store := testStateStore(t)

	partition1 := &pbpartition.Partition{Name: "partition-1"}
	partition2 := &pbpartition.Partition{Name: "partition-2"}
	require.NoError(t, store.PartitionWrite(index, partition1))
	require.NoError(t, store.PartitionWrite(index, partition2))

	entry1 := &structs.IngressGatewayConfigEntry{
		Name:           "gw",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition1.Name, acl.DefaultNamespaceName),
	}
	entry2 := &structs.IngressGatewayConfigEntry{
		Name:           "gw",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition2.Name, acl.DefaultNamespaceName),
	}
	require.NoError(t, store.EnsureConfigEntry(index, entry1))
	require.NoError(t, store.EnsureConfigEntry(index, entry2))

	testCases := map[string]struct {
		subject   stream.Subject
		numEvents int
	}{
		"named entry and partition": {
			subject: EventSubjectConfigEntry{
				Name:           "gw",
				EnterpriseMeta: &acl.EnterpriseMeta{Partition: partition1.Name},
			},
			numEvents: 1,
		},
		"wildcard": {
			subject:   stream.SubjectWildcard,
			numEvents: 2,
		},
	}
	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			buf := &snapshotAppender{}

			idx, err := store.IngressGatewaySnapshot(stream.SubscribeRequest{Subject: tc.subject}, buf)
			require.NoError(t, err)
			require.Equal(t, index, idx)

			require.Len(t, buf.events, 1)
			require.Len(t, buf.events[0], tc.numEvents)
		})
	}
}

func TestServiceIntentionsSnapshot_Enterprise(t *testing.T) {
	const index uint64 = 123

	store := testStateStore(t)

	partition1 := &pbpartition.Partition{Name: "partition-1"}
	partition2 := &pbpartition.Partition{Name: "partition-2"}
	require.NoError(t, store.PartitionWrite(index, partition1))
	require.NoError(t, store.PartitionWrite(index, partition2))

	entry1 := &structs.ServiceIntentionsConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition1.Name, acl.DefaultNamespaceName),
	}
	entry2 := &structs.ServiceIntentionsConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition2.Name, acl.DefaultNamespaceName),
	}
	require.NoError(t, store.EnsureConfigEntry(index, entry1))
	require.NoError(t, store.EnsureConfigEntry(index, entry2))

	testCases := map[string]struct {
		subject   stream.Subject
		numEvents int
	}{
		"named entry and partition": {
			subject: EventSubjectConfigEntry{
				Name:           "web",
				EnterpriseMeta: &acl.EnterpriseMeta{Partition: partition1.Name},
			},
			numEvents: 1,
		},
		"wildcard": {
			subject:   stream.SubjectWildcard,
			numEvents: 2,
		},
	}
	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			buf := &snapshotAppender{}

			idx, err := store.ServiceIntentionsSnapshot(stream.SubscribeRequest{Subject: tc.subject}, buf)
			require.NoError(t, err)
			require.Equal(t, index, idx)

			require.Len(t, buf.events, 1)
			require.Len(t, buf.events[0], tc.numEvents)
		})
	}
}

func TestSamenessGroupSnapshot_Enterprise(t *testing.T) {
	const index uint64 = 123

	store := testStateStore(t)

	partition1 := &pbpartition.Partition{Name: "partition-1"}
	partition2 := &pbpartition.Partition{Name: "partition-2"}
	require.NoError(t, store.PartitionWrite(index, partition1))
	require.NoError(t, store.PartitionWrite(index, partition2))

	entry1 := &structs.SamenessGroupConfigEntry{
		Name:           "sg",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition1.Name, acl.DefaultNamespaceName),
	}
	entry2 := &structs.SamenessGroupConfigEntry{
		Name:           "sg",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition2.Name, acl.DefaultNamespaceName),
	}
	require.NoError(t, store.EnsureConfigEntry(index, entry1))
	require.NoError(t, store.EnsureConfigEntry(index, entry2))

	testCases := map[string]struct {
		subject   stream.Subject
		numEvents int
	}{
		"named entry and partition": {
			subject: EventSubjectConfigEntry{
				Name:           "sg",
				EnterpriseMeta: &acl.EnterpriseMeta{Partition: partition1.Name},
			},
			numEvents: 1,
		},
		"wildcard": {
			subject:   stream.SubjectWildcard,
			numEvents: 2,
		},
	}
	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			buf := &snapshotAppender{}

			idx, err := store.SamenessGroupSnapshot(stream.SubscribeRequest{Subject: tc.subject}, buf)
			require.NoError(t, err)
			require.Equal(t, index, idx)

			require.Len(t, buf.events, 1)
			require.Len(t, buf.events[0], tc.numEvents)
		})
	}
}
