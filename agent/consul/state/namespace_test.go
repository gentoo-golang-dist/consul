//go:build consulent
// +build consulent

package state

import (
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/consul/acl"
	pbacl "github.com/hashicorp/consul/proto/private/pbacl"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

var (
	testDeletedAt time.Time = time.Date(2019, 9, 15, 12, 0, 0, 0, time.UTC)
)

func testIndexerTableNamespace() map[string]indexerTestCase {
	now := time.Now()
	obj := &pbnamespace.Namespace{
		Name:      "TheName",
		Partition: "PartItioN",
		DeletedAt: timestamppb.New(now),
	}
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: Query{
					Value:          "TheNAME",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "partITION"},
				},
				expected: []byte("partition\x00thename\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("partition\x00thename\x00"),
			},
			prefix: []indexValue{
				{
					source:   "PartItioN",
					expected: []byte("partition\x00"),
				},
			},
		},
		indexDeleted: {
			read: indexValue{
				source: BoolQuery{
					Value:          true,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "partITION"},
				},
				expected: []byte("\x01"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("\x01"),
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: BoolQuery{
							Value:          false,
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "partITION"},
						},
						expected: []byte("\x00"),
					},
					write: indexValue{
						source: &pbnamespace.Namespace{
							Name:      "TheName",
							Partition: "PartItioN",
						},
						expected: []byte("\x00"),
					},
				},
			},
		},
	}
}

func testIndexerTableNamespaceDeletions() map[string]indexerTestCase {
	obj := &pbnamespace.NamespaceDeletionStatus{
		Name:      "TheName",
		Partition: "PartItioN",
	}
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: Query{
					Value:          "TheNAME",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "partITION"},
				},
				expected: []byte("partition\x00thename\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("partition\x00thename\x00"),
			},
		},
	}
}

func insertTestNamespaces(t *testing.T, s *Store) {
	t.Helper()

	// these are defined in acl_test.go but we want to inject
	// the policies and roles so we can link against them
	setupGlobalManagement(t, s)
	setupExtraPoliciesAndRoles(t, s)

	// expressly NOT using the NamespaceWrite method on the
	// state store to avoid circular dependencies in tests
	// write test requiring the ability to read and a read
	// test requiring the ability to write.
	tx := s.db.WriteTxn(0)
	defer tx.Abort()
	err := tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "no-acls",
		CreateIndex: 4,
		ModifyIndex: 4,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "deleted",
		DeletedAt:   timestamppb.New(testDeletedAt),
		CreateIndex: 5,
		ModifyIndex: 5,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespaceDeletions, &pbnamespace.NamespaceDeletionStatus{
		Name:        "deleted",
		DeletedAt:   timestamppb.New(testDeletedAt),
		CreateIndex: 5,
		ModifyIndex: 5,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name: "acl-policy-defaults",
		ACLs: &pbnamespace.NamespaceACLConfig{
			PolicyDefaults: []*pbacl.ACLLink{
				{ID: testPolicyID_A},
				{ID: testPolicyID_C},
			},
		},
		CreateIndex: 6,
		ModifyIndex: 6,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name: "acl-role-defaults",
		ACLs: &pbnamespace.NamespaceACLConfig{
			RoleDefaults: []*pbacl.ACLLink{
				{ID: testRoleID_A},
				{ID: testRoleID_B},
			},
		},
		CreateIndex: 7,
		ModifyIndex: 7,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name: "acl-role-and-policy-defaults",
		ACLs: &pbnamespace.NamespaceACLConfig{
			PolicyDefaults: []*pbacl.ACLLink{
				{ID: testPolicyID_A},
				{ID: testPolicyID_C},
			},
			RoleDefaults: []*pbacl.ACLLink{
				{ID: testRoleID_A},
				{ID: testRoleID_B},
			},
		},
		CreateIndex: 8,
		ModifyIndex: 8,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "no-acls-default-partition",
		CreateIndex: 9,
		ModifyIndex: 9,
		Partition:   pbpartition.DefaultName,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "no-acls-foo-partition",
		CreateIndex: 10,
		ModifyIndex: 10,
		Partition:   "foo",
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "no-acls-foo-partition-2",
		CreateIndex: 11,
		ModifyIndex: 11,
		Partition:   "foo",
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "deleted-foo-partition",
		DeletedAt:   timestamppb.New(testDeletedAt),
		CreateIndex: 12,
		ModifyIndex: 12,
		Partition:   "foo",
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespaceDeletions, &pbnamespace.NamespaceDeletionStatus{
		Name:        "deleted-foo-partition",
		DeletedAt:   timestamppb.New(testDeletedAt),
		CreateIndex: 12,
		ModifyIndex: 12,
		Partition:   "foo",
	})
	require.NoError(t, err)

	err = tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableNamespace, pbpartition.DefaultName), 9})
	require.NoError(t, err)
	err = tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableNamespace, "foo"), 12})
	require.NoError(t, err)
	err = tx.Insert(tableIndex, &IndexEntry{tableNamespaceDeletions, 12})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}

func testNamespaceStore(t *testing.T) *Store {
	t.Helper()
	s := testStateStore(t)
	insertTestNamespaces(t, s)
	return s
}

func TestStateStore_Namespace_Read(t *testing.T) {
	t.Run("no-acls", func(t *testing.T) {
		s := testNamespaceStore(t)
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "no-acls"})
		require.NoError(t, err)
		require.Equal(t, uint64(4), idx)
		require.Equal(t, "no-acls", ns.Name)
		require.Nil(t, ns.ACLs)
		require.Nil(t, ns.DeletedAt)
		require.Equal(t, uint64(4), ns.CreateIndex)
		require.Equal(t, uint64(4), ns.ModifyIndex)
	})

	t.Run("deleted", func(t *testing.T) {
		s := testNamespaceStore(t)
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "deleted"})
		require.NoError(t, err)
		require.Equal(t, uint64(5), idx)
		require.Equal(t, "deleted", ns.Name)
		require.Nil(t, ns.ACLs)
		require.Equal(t, testDeletedAt, ns.DeletedAt.AsTime())
		require.Equal(t, uint64(5), ns.CreateIndex)
		require.Equal(t, uint64(5), ns.ModifyIndex)
	})

	t.Run("acl-policy-defaults", func(t *testing.T) {
		s := testNamespaceStore(t)
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "acl-policy-defaults"})
		require.NoError(t, err)
		require.Equal(t, uint64(6), idx)
		require.Equal(t, "acl-policy-defaults", ns.Name)
		require.NotNil(t, ns.ACLs)
		require.Len(t, ns.ACLs.PolicyDefaults, 2)
		require.Equal(t, testPolicyID_A, ns.ACLs.PolicyDefaults[0].ID)
		require.Equal(t, "node-read", ns.ACLs.PolicyDefaults[0].Name)
		require.Equal(t, testPolicyID_C, ns.ACLs.PolicyDefaults[1].ID)
		require.Equal(t, "acl-read", ns.ACLs.PolicyDefaults[1].Name)
		require.Empty(t, ns.ACLs.RoleDefaults)
		require.Nil(t, ns.DeletedAt)
		require.Equal(t, uint64(6), ns.CreateIndex)
		require.Equal(t, uint64(6), ns.ModifyIndex)
	})

	t.Run("acl-role-defaults", func(t *testing.T) {
		s := testNamespaceStore(t)
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "acl-role-defaults"})
		require.NoError(t, err)
		require.Equal(t, uint64(7), idx)
		require.Equal(t, "acl-role-defaults", ns.Name)
		require.NotNil(t, ns.ACLs)
		require.Empty(t, ns.ACLs.PolicyDefaults)
		require.Len(t, ns.ACLs.RoleDefaults, 2)
		require.Equal(t, testRoleID_A, ns.ACLs.RoleDefaults[0].ID)
		require.Equal(t, "node-read-role", ns.ACLs.RoleDefaults[0].Name)
		require.Equal(t, testRoleID_B, ns.ACLs.RoleDefaults[1].ID)
		require.Equal(t, "agent-read-role", ns.ACLs.RoleDefaults[1].Name)
		require.Nil(t, ns.DeletedAt)
		require.Equal(t, uint64(7), ns.CreateIndex)
		require.Equal(t, uint64(7), ns.ModifyIndex)
	})

	t.Run("acl-role-and-policy-defaults", func(t *testing.T) {
		s := testNamespaceStore(t)
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "acl-role-and-policy-defaults"})
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)
		require.Equal(t, "acl-role-and-policy-defaults", ns.Name)
		require.NotNil(t, ns.ACLs)
		require.Len(t, ns.ACLs.PolicyDefaults, 2)
		require.Equal(t, testPolicyID_A, ns.ACLs.PolicyDefaults[0].ID)
		require.Equal(t, "node-read", ns.ACLs.PolicyDefaults[0].Name)
		require.Equal(t, testPolicyID_C, ns.ACLs.PolicyDefaults[1].ID)
		require.Equal(t, "acl-read", ns.ACLs.PolicyDefaults[1].Name)
		require.Len(t, ns.ACLs.RoleDefaults, 2)
		require.Equal(t, testRoleID_A, ns.ACLs.RoleDefaults[0].ID)
		require.Equal(t, "node-read-role", ns.ACLs.RoleDefaults[0].Name)
		require.Equal(t, testRoleID_B, ns.ACLs.RoleDefaults[1].ID)
		require.Equal(t, "agent-read-role", ns.ACLs.RoleDefaults[1].Name)
		require.Nil(t, ns.DeletedAt)
		require.Equal(t, uint64(8), ns.CreateIndex)
		require.Equal(t, uint64(8), ns.ModifyIndex)
	})

	t.Run("not-found", func(t *testing.T) {
		s := testNamespaceStore(t)
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "not-found"})
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Nil(t, ns)
	})

	t.Run("no-acls-default-partition", func(t *testing.T) {
		s := testNamespaceStore(t)
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "no-acls-default-partition"})
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.NotNil(t, ns)
		require.Equal(t, "no-acls-default-partition", ns.Name)
		require.Equal(t, pbpartition.DefaultName, ns.PartitionOrDefault())
		require.Equal(t, uint64(9), ns.CreateIndex)
		require.Equal(t, uint64(9), ns.ModifyIndex)
	})

	t.Run("no-acls-foo-partition", func(t *testing.T) {
		s := testNamespaceStore(t)
		q := Query{Value: "no-acls-foo-partition", EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"}}
		idx, ns, err := s.NamespaceRead(nil, q)
		require.NoError(t, err)
		require.Equal(t, uint64(10), idx)
		require.NotNil(t, ns)
		require.Equal(t, "no-acls-foo-partition", ns.Name)
		require.Equal(t, "foo", ns.PartitionOrDefault())
		require.Equal(t, uint64(10), ns.CreateIndex)
		require.Equal(t, uint64(10), ns.ModifyIndex)
	})

	t.Run("not-found-partition", func(t *testing.T) {
		s := testNamespaceStore(t)
		q := Query{Value: "not-found-foo-partition", EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"}}
		idx, ns, err := s.NamespaceRead(nil, q)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)
		require.Nil(t, ns)
	})
}

func TestStateStore_Namespace_List(t *testing.T) {
	s := testNamespaceStore(t)

	sliceify := func(namespaces []*pbnamespace.Namespace) []string {
		var nsNames []string
		for _, ns := range namespaces {
			nsNames = append(nsNames, ns.Name)
		}
		sort.Strings(nsNames)
		return nsNames
	}

	t.Run("default-partition", func(t *testing.T) {
		idx, namespaces, err := s.NamespaceList(nil, pbpartition.DefaultName)

		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)

		for _, ns := range namespaces {
			// basically just ensuring that role and policy links get resolved during listing
			if ns.Name == "acl-role-and-policy-defaults" {
				require.NotNil(t, ns.ACLs)
				require.Len(t, ns.ACLs.PolicyDefaults, 2)
				require.Equal(t, testPolicyID_A, ns.ACLs.PolicyDefaults[0].ID)
				require.Equal(t, "node-read", ns.ACLs.PolicyDefaults[0].Name)
				require.Equal(t, testPolicyID_C, ns.ACLs.PolicyDefaults[1].ID)
				require.Equal(t, "acl-read", ns.ACLs.PolicyDefaults[1].Name)
				require.Len(t, ns.ACLs.RoleDefaults, 2)
				require.Equal(t, testRoleID_A, ns.ACLs.RoleDefaults[0].ID)
				require.Equal(t, "node-read-role", ns.ACLs.RoleDefaults[0].Name)
				require.Equal(t, testRoleID_B, ns.ACLs.RoleDefaults[1].ID)
				require.Equal(t, "agent-read-role", ns.ACLs.RoleDefaults[1].Name)
				require.Nil(t, ns.DeletedAt)
				require.Equal(t, uint64(8), ns.CreateIndex)
				require.Equal(t, uint64(8), ns.ModifyIndex)
			}
		}

		require.Equal(t, []string{
			"acl-policy-defaults",
			"acl-role-and-policy-defaults",
			"acl-role-defaults",
			"deleted",
			"no-acls",
			"no-acls-default-partition",
		}, sliceify(namespaces))
	})

	t.Run("foo-partition", func(t *testing.T) {
		idx, namespaces, err := s.NamespaceList(nil, "foo")

		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Equal(t, []string{"deleted-foo-partition", "no-acls-foo-partition", "no-acls-foo-partition-2"}, sliceify(namespaces))
	})

	t.Run("all deleted", func(t *testing.T) {
		idx, namespaces, err := s.NamespaceListDeleted(nil)

		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		var nsNames []string
		for _, ns := range namespaces {
			nsNames = append(nsNames, ns.Name)
		}
		sort.Strings(nsNames)
		require.Equal(t, []string{"deleted", "deleted-foo-partition"}, nsNames)
	})
}

func TestStateStore_Namespace_Write(t *testing.T) {
	t.Run("create-deleted", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name:      "foo",
			DeletedAt: timestamppb.New(testDeletedAt),
		}, false)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot create namespace that is marked for deletion")
	})

	t.Run("create", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
		}, false)
		require.NoError(t, err)

		idx, ns, err := s.NamespaceRead(nil, Query{Value: "foo"})
		require.NoError(t, err)
		require.Equal(t, uint64(42), idx)
		require.NotNil(t, ns)
		require.Equal(t, "foo", ns.Name)
		require.Equal(t, uint64(42), ns.CreateIndex)
		require.Equal(t, uint64(42), ns.ModifyIndex)
	})

	t.Run("create-within-partitions", func(t *testing.T) {
		s := testStateStore(t)

		err := s.PartitionWrite(40, &pbpartition.Partition{
			Name:        "first",
			Description: "created",
		})
		require.NoError(t, err)

		err = s.PartitionWrite(41, &pbpartition.Partition{
			Name:        "second",
			Description: "created",
		})
		require.NoError(t, err)

		err = s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name:        "foo",
			Description: "a",
			Partition:   "first",
		}, false)
		require.NoError(t, err)

		err = s.NamespaceWrite(43, &pbnamespace.Namespace{
			Name:        "foo",
			Description: "b",
			Partition:   "second",
		}, false)
		require.NoError(t, err)

		q := Query{Value: "foo", EnterpriseMeta: acl.EnterpriseMeta{Partition: "first"}}
		idx, ns, err := s.NamespaceRead(nil, q)
		require.NoError(t, err)
		require.Equal(t, uint64(42), idx)
		require.NotNil(t, ns)
		require.Equal(t, "foo", ns.Name)
		require.Equal(t, "a", ns.Description)
		require.Equal(t, "first", ns.PartitionOrDefault())
		require.Equal(t, uint64(42), ns.CreateIndex)
		require.Equal(t, uint64(42), ns.ModifyIndex)

		q = Query{Value: "foo", EnterpriseMeta: acl.EnterpriseMeta{Partition: "second"}}
		idx, ns, err = s.NamespaceRead(nil, q)
		require.NoError(t, err)
		require.Equal(t, uint64(43), idx)
		require.NotNil(t, ns)
		require.Equal(t, "foo", ns.Name)
		require.Equal(t, "b", ns.Description)
		require.Equal(t, "second", ns.PartitionOrDefault())
		require.Equal(t, uint64(43), ns.CreateIndex)
		require.Equal(t, uint64(43), ns.ModifyIndex)
	})

	t.Run("acl-resolve", func(t *testing.T) {
		s := testNamespaceStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{ID: testPolicyID_A},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{ID: testRoleID_A},
				},
			},
		}, false)

		require.NoError(t, err)

		tx := s.db.Txn(false)
		defer tx.Abort()

		nsRaw, err := tx.First(tableNamespace, indexID, Query{Value: "foo"})
		require.NoError(t, err)
		require.NotNil(t, nsRaw)

		ns := nsRaw.(*pbnamespace.Namespace)
		require.NotNil(t, ns.ACLs)
		require.Len(t, ns.ACLs.PolicyDefaults, 1)
		require.Len(t, ns.ACLs.RoleDefaults, 1)
		require.Equal(t, "node-read", ns.ACLs.PolicyDefaults[0].Name)
		require.Equal(t, "node-read-role", ns.ACLs.RoleDefaults[0].Name)
	})

	t.Run("acl-missing-policy-id", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{Name: "node-read"},
				},
			},
		}, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Encountered an ACL resource linked by Name in the state store")
	})

	t.Run("acl-missing-policy-id-allowed", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID:   "a5c167c9-e245-42f0-8f68-ed9bc29312ac",
						Name: "some-policy",
					},
				},
			},
		}, true)
		require.NoError(t, err)
		_, ns, err := s.NamespaceRead(nil, Query{Value: "foo"})
		require.NoError(t, err)
		require.NotNil(t, ns)
	})

	t.Run("acl-unresolvable-policy-id", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{ID: "9a9eeabd-69d9-4db9-9b4d-828fdba45b75"},
				},
			},
		}, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such policy with ID:")
	})

	t.Run("acl-missing-role-id", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				RoleDefaults: []*pbacl.ACLLink{
					{Name: "node-read-role"},
				},
			},
		}, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Encountered an ACL resource linked by Name in the state store")
	})

	t.Run("acl-missing-role-id-allowed", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID:   "82830a01-ccea-4b9a-aa14-60d03bd1bd57",
						Name: "node-read-role",
					},
				},
			},
		}, true)
		require.NoError(t, err)
		_, ns, err := s.NamespaceRead(nil, Query{Value: "foo"})
		require.NoError(t, err)
		require.NotNil(t, ns)
	})

	t.Run("acl-unresolvable-role-id", func(t *testing.T) {
		s := testStateStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "foo",
			ACLs: &pbnamespace.NamespaceACLConfig{
				RoleDefaults: []*pbacl.ACLLink{
					{ID: "9a9eeabd-69d9-4db9-9b4d-828fdba45b75"},
				},
			},
		}, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such role with ID:")
	})

	t.Run("update", func(t *testing.T) {
		s := testNamespaceStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name:      "no-acls",
			DeletedAt: timestamppb.New(testDeletedAt),
		}, false)
		require.NoError(t, err)

		// ensure the update took effect and raft indices got updated accordingly
		idx, ns, err := s.NamespaceRead(nil, Query{Value: "no-acls"})
		require.NoError(t, err)
		require.Equal(t, uint64(42), idx)
		require.NotNil(t, ns)
		require.Equal(t, "no-acls", ns.Name)
		require.Equal(t, testDeletedAt, ns.DeletedAt.AsTime())
		require.Equal(t, uint64(4), ns.CreateIndex)
		require.Equal(t, uint64(42), ns.ModifyIndex)
	})

	t.Run("update-deleted", func(t *testing.T) {
		s := testNamespaceStore(t)

		err := s.NamespaceWrite(42, &pbnamespace.Namespace{
			Name: "deleted",
		}, false)

		require.Error(t, err)
		require.Contains(t, err.Error(), "cannot write to namespace \"deleted\" that is marked for deletion")
	})
}

func TestStateStore_Namespace_Delete(t *testing.T) {
	t.Run("default-partition", func(t *testing.T) {
		s := testNamespaceStore(t)

		err := s.NamespaceDelete(9, Query{Value: "no-acls"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot delete a namespace without first marking for deletion")

		err = s.NamespaceDelete(9, Query{Value: "deleted"})
		require.NoError(t, err)

		idx, ns, err := s.NamespaceRead(nil, Query{Value: "deleted"})
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Nil(t, ns)
	})
	t.Run("foo-partition", func(t *testing.T) {
		s := testNamespaceStore(t)

		q := Query{Value: "no-acls-foo-partition", EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"}}
		err := s.NamespaceDelete(12, q)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot delete a namespace without first marking for deletion")

		q = Query{Value: "deleted-foo-partition", EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"}}
		err = s.NamespaceDelete(12, q)
		require.NoError(t, err)

		idx, ns, err := s.NamespaceRead(nil, q)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)
		require.Nil(t, ns)
	})
}
