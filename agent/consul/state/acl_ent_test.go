//go:build consulent

package state

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func testIndexerTableACLPolicies() map[string]indexerTestCase {
	obj := &structs.ACLPolicy{
		ID:             "123e4567-e89b-12d3-a456-426614174abc",
		Name:           "PoLiCyNaMe",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}
	encodedID := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9b, 0x12, 0xd3, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x4a, 0xbc}
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source:   obj.ID,
				expected: encodedID,
			},
			write: indexValue{
				source:   obj,
				expected: encodedID,
			},
		},
		indexName: {
			read: indexValue{
				source: Query{
					Value:          "PolicyName",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"}},
				expected: []byte("ap1\x00ns1\x00policyname\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00policyname\x00"),
			},
		},
	}
}

func testIndexerTableACLTokens() map[string]indexerTestCase {
	policyID1 := "123e4567-e89a-12d7-a456-426614174001"
	policyID2 := "123e4567-e89a-12d7-a456-426614174002"
	roleID1 := "123e4567-e89a-12d7-a457-426614174001"
	roleID2 := "123e4567-e89a-12d7-a457-426614174002"
	date := time.Date(2008, 01, 02, 02, 23, 22, 04, time.UTC)
	obj := &structs.ACLToken{
		AccessorID:     "123e4567-e89a-12d7-a456-426614174abc",
		SecretID:       "123e4567-e89a-12d7-a456-426614174abd",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		Policies: []structs.ACLTokenPolicyLink{
			{ID: policyID1}, {ID: policyID2},
		},
		Roles: []structs.ACLTokenRoleLink{
			{ID: roleID1}, {ID: roleID2},
		},
		AuthMethod:                  "test-Auth-Method",
		ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{AuthMethodNamespace: "Ns2"},
		Local:                       true,
		ExpirationTime:              &date,
	}
	encodedPID1 := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x40, 0x01}
	encodedPID2 := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x40, 0x02}
	encodedRID1 := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x57, 0x42, 0x66, 0x14, 0x17, 0x40, 0x1}
	encodedRID2 := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x57, 0x42, 0x66, 0x14, 0x17, 0x40, 0x2}
	dateBytes := []byte{0x0, 0x0, 0x0, 0x0, 0x47, 0x7a, 0xf5, 0x9a}
	return map[string]indexerTestCase{
		indexPolicies: {
			read: indexValue{
				source: Query{
					Value:          policyID1,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: append([]byte("ap1\x00ns1\x00"), encodedPID1...),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					append([]byte("ap1\x00ns1\x00"), encodedPID1...),
					append([]byte("ap1\x00ns1\x00"), encodedPID2...),
				},
			},
		},
		indexRoles: {
			read: indexValue{
				source: Query{
					Value:          roleID1,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: append([]byte("ap1\x00ns1\x00"), encodedRID1...),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					append([]byte("ap1\x00ns1\x00"), encodedRID1...),
					append([]byte("ap1\x00ns1\x00"), encodedRID2...),
				},
			},
		},
		indexAuthMethod: {
			read: indexValue{
				source: AuthMethodQuery{
					Value:             "test-Auth-Method",
					EnterpriseMeta:    acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					AuthMethodEntMeta: acl.EnterpriseMeta{Namespace: "Ns2"},
				},
				expected: append(append([]byte("ap1\x00ns1\x00"), []byte("test-auth-method")...), []byte("\x00ns2\x00")...),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					append(append([]byte("ap1\x00*\x00"), []byte("test-auth-method")...), []byte("\x00ns2\x00")...),
					append(append([]byte("ap1\x00ns1\x00"), []byte("test-auth-method")...), []byte("\x00ns2\x00")...),
				},
			},
		},
		indexLocality: {
			read: indexValue{
				source: BoolQuery{
					Value:          true,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: append([]byte("ap1\x00ns1\x00"), []byte{0x01}...),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					append([]byte("ap1\x00*\x00"), []byte{0x01}...),
					append([]byte("ap1\x00ns1\x00"), []byte{0x01}...),
				},
			},
		},
		indexExpiresLocal: {
			read: indexValue{
				source: &TimeQuery{
					Value:          date,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: dateBytes,
			},
			write: indexValue{
				source:   obj,
				expected: dateBytes,
			},
		},
		indexExpiresGlobal: {
			read: indexValue{
				source: &TimeQuery{
					Value:          date,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: dateBytes,
			},
			write: indexValue{
				source:               obj,
				expectedIndexMissing: true,
			},
		},
	}
}
func testIndexerTableACLRoles() map[string]indexerTestCase {
	policyID1 := "123e4567-e89a-12d7-a456-426614174001"
	policyID2 := "123e4567-e89a-12d7-a456-426614174002"
	obj := &structs.ACLRole{
		ID:             "123e4567-e89a-12d7-a456-426614174abc",
		Name:           "RoLe",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		Policies: []structs.ACLRolePolicyLink{
			{ID: policyID1}, {ID: policyID2},
		},
	}
	encodedID := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x4a, 0xbc}
	encodedPID1 := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x40, 0x01}
	encodedPID2 := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x40, 0x02}
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source:   obj.ID,
				expected: encodedID,
			},
			write: indexValue{
				source:   obj,
				expected: encodedID,
			},
		},
		indexName: {
			read: indexValue{
				source: Query{
					Value:          "RoLe",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00role\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00role\x00"),
			},
		},
		indexPolicies: {
			read: indexValue{
				source: Query{
					Value:          policyID1,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: append([]byte("ap1\x00ns1\x00"), encodedPID1...),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					append([]byte("ap1\x00ns1\x00"), encodedPID1...),
					append([]byte("ap1\x00ns1\x00"), encodedPID2...),
				},
			},
		},
	}
}

func testIndexerTableACLBindingRules() map[string]indexerTestCase {
	obj := &structs.ACLBindingRule{
		ID:             "123e4567-e89a-12d7-a456-426614174abc",
		AuthMethod:     "BinDingRuLe",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}
	encodedID := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9a, 0x12, 0xd7, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x4a, 0xbc}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source:   obj.ID,
				expected: encodedID,
			},
			write: indexValue{
				source:   obj,
				expected: encodedID,
			},
		},

		indexAuthMethod: {
			read: indexValue{
				source: Query{
					Value:          "BinDingRuLe",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00ns1\x00bindingrule\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00bindingrule\x00"),
			},
		},
	}
}

func testIndexerTableACLAuthMethods() map[string]indexerTestCase {
	obj := &structs.ACLAuthMethod{
		Name:           "ThEAuthMethod",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}
	encodedName := []byte{0x61, 0x70, 0x31, 0x0, 0x6e, 0x73, 0x31, 0x0, 0x74, 0x68, 0x65, 0x61, 0x75, 0x74, 0x68, 0x6d, 0x65, 0x74, 0x68, 0x6f, 0x64, 0x0}
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: Query{
					Value:          obj.Name,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: encodedName,
			},
			write: indexValue{
				source:   obj,
				expected: encodedName,
			},
		},
	}
}

const (
	testRoleID_C = "8fb230ed-07d6-47c0-8379-83cf9a37a8c0"
	testRoleID_D = "2f2c9c6c-e2a3-4014-8869-0e9ccfdfd7bb"
	testRoleID_E = "52d970b2-88b9-4d2d-bd20-bea3cf1f5810"
	testRoleID_F = "1612cc05-fa07-4b51-bde4-e9cdaef8b81c"

	testBindingRuleID_A = "dddeeaf5-3335-47b4-a544-c9b47d26cabf"
	testBindingRuleID_B = "351627f8-a845-40b9-97ed-37d29bb225bc"
	testBindingRuleID_C = "69d0bf1a-3e2d-4409-bb17-cd80ae7e1ae1"
)

func testEntACLStateStore(t *testing.T) *Store {
	s := testStateStore(t)
	setupGlobalManagement(t, s)
	setupAnonymous(t, s)

	// Insert the default Partition
	if err := s.PartitionWrite(100, &pbpartition.Partition{Name: pbpartition.DefaultName}); err != nil {
		t.Fatalf("err: %s", err)
	}

	// Insert the default Namespace
	err := s.NamespaceWrite(123, &pbnamespace.Namespace{Name: "default"}, true)
	require.NoError(t, err)

	err = s.NamespaceWrite(124, &pbnamespace.Namespace{Name: "foo"}, true)
	require.NoError(t, err)

	err = s.NamespaceWrite(125, &pbnamespace.Namespace{Name: "food"}, true)
	require.NoError(t, err)

	return s
}

func setupExtraEntPolicies(t *testing.T, s *Store) {
	policies := structs.ACLPolicies{
		&structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "node-read",
			Description:    "Allows reading all node information",
			Rules:          `node_prefix "" { policy = "read" }`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		&structs.ACLPolicy{
			ID:             testPolicyID_B,
			Name:           "agent-read",
			Description:    "Allows reading all node information",
			Rules:          `agent_prefix "" { policy = "read" }`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		&structs.ACLPolicy{
			ID:             testPolicyID_C,
			Name:           "acl-read",
			Description:    "Allows acl read",
			Rules:          `acl = "read"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		},
		&structs.ACLPolicy{
			ID:             testPolicyID_D,
			Name:           "acl-write",
			Description:    "Allows acl write",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		},
		&structs.ACLPolicy{
			ID:             testPolicyID_E,
			Name:           "kv-read",
			Description:    "Allows kv read",
			Rules:          `key_prefix "" { policy = "read" }`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		},
	}

	for _, policy := range policies {
		policy.SetHash(true)
	}

	require.NoError(t, s.ACLPolicyBatchSet(2, policies))
}

func setupExtraEntAuthMethods(t *testing.T, s *Store) {
	methods := structs.ACLAuthMethods{
		&structs.ACLAuthMethod{
			Name:           "test",
			Type:           "testing",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		&structs.ACLAuthMethod{
			Name:           "test",
			Type:           "testing",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		},
		&structs.ACLAuthMethod{
			Name:           "test2",
			Type:           "testing",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
	}
	require.NoError(t, s.ACLAuthMethodBatchSet(2, methods))
}

func TestACLPolicy_Enterprise(t *testing.T) {
	t.Parallel()

	// cant set a policy in a non-existent namespace
	t.Run("invalid-namespace", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		policy := structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}

		err := s.ACLPolicySet(200, &policy)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"bar\" does not exist")
	})

	// cant change a policies namespace
	t.Run("namespace-change", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		policy := &structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, s.ACLPolicySet(200, policy))

		policy = &structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		err := s.ACLPolicySet(200, policy)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL policies' namespace is not permitted")
	})

	// this test is meant to test the basic setting/getting of namespaced policies
	t.Run("basic", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		policy := structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLPolicySet(200, &policy))

		// retrieval by id shouldn't need a namespace
		idx, rpolicy, err := s.ACLPolicyGetByID(nil, testPolicyID_A, nil)
		require.NoError(t, err)
		require.NotNil(t, rpolicy)
		require.Equal(t, uint64(200), idx)
		require.Equal(t, "test-policy", rpolicy.Name)
		require.Equal(t, "foo", rpolicy.EnterpriseMeta.Namespace)

		// use default namespace - shouldn't be found
		_, rpolicy, err = s.ACLPolicyGetByName(nil, "test-policy", nil)
		require.NoError(t, err)
		require.Nil(t, rpolicy)

		// use actual namespace - should be found
		_, rpolicy, err = s.ACLPolicyGetByName(nil, "test-policy", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, rpolicy)
		require.Equal(t, testPolicyID_A, rpolicy.ID)
	})

	// This test is meant to test out that policy names only must be unique within
	// a single namespace and that each namespace also gets its own index entry
	t.Run("duplicate-names", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		policy := &structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLPolicySet(200, policy))

		policy = &structs.ACLPolicy{
			ID:             testPolicyID_B,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		// This shouldn't error even with the same policy name because policy names
		// must be unique only within a namespace
		require.NoError(t, s.ACLPolicySet(300, policy))

		idx, rpolicy, err := s.ACLPolicyGetByID(nil, testPolicyID_A, nil)
		require.NoError(t, err)
		require.NotNil(t, rpolicy)
		require.Equal(t, uint64(200), idx)

		idx, rpolicy, err = s.ACLPolicyGetByID(nil, testPolicyID_B, nil)
		require.NoError(t, err)
		require.NotNil(t, rpolicy)
		require.Equal(t, uint64(300), idx)

		idx, rpolicy, err = s.ACLPolicyGetByID(nil, testPolicyID_C, nil)
		require.NoError(t, err)
		require.Nil(t, rpolicy)
		require.Equal(t, uint64(300), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()
		require.Equal(t, uint64(200), aclPolicyMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "foo"}))
		require.Equal(t, uint64(300), aclPolicyMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "default"}))
	})

	// this test ensures deletions by id and name work for namespaced policies
	// including when names are duplicated between namespaces.
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		policy := &structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLPolicySet(200, policy))

		policy = &structs.ACLPolicy{
			ID:             testPolicyID_B,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		// This shouldn't error even with the same policy name because policy names
		// must be unique only within a namespace
		require.NoError(t, s.ACLPolicySet(300, policy))

		// Delete from the foo namespace (should not delete the one in the default namespace)
		require.NoError(t, s.ACLPolicyDeleteByName(400, "test-policy", &acl.EnterpriseMeta{Namespace: "foo"}))
		// ensure the policy is gone
		_, rpolicy, err := s.ACLPolicyGetByName(nil, "test-policy", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, rpolicy)
		// ensure we cannot get it by id either
		_, rpolicy, err = s.ACLPolicyGetByID(nil, testPolicyID_A, nil)
		require.NoError(t, err)
		require.Nil(t, rpolicy)
		// ensure the one in the default ns is still here
		_, rpolicy, err = s.ACLPolicyGetByName(nil, "test-policy", &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.NotNil(t, rpolicy)
		require.Equal(t, "default", rpolicy.Namespace)

		// delete by id in the default ns
		require.NoError(t, s.ACLPolicyDeleteByID(500, testPolicyID_B, nil))
		// ensure we cannot retrieve by name
		_, rpolicy, err = s.ACLPolicyGetByName(nil, "test-policy", &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.Nil(t, rpolicy)
		// ensure we cannot retrieve by id
		_, rpolicy, err = s.ACLPolicyGetByID(nil, testPolicyID_B, nil)
		require.NoError(t, err)
		require.Nil(t, rpolicy)
	})

	// this test is meant to test listing policies within an individual namespace
	// as well as listing policies in all namespaces.
	t.Run("list", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		policy := &structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, s.ACLPolicySet(200, policy))

		policy = &structs.ACLPolicy{
			ID:             testPolicyID_B,
			Name:           "test-policy",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}
		require.NoError(t, s.ACLPolicySet(201, policy))

		policy = &structs.ACLPolicy{
			ID:             testPolicyID_C,
			Name:           "test-policy2",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, s.ACLPolicySet(202, policy))

		policy = &structs.ACLPolicy{
			ID:             testPolicyID_E,
			Name:           "test-policy-in-food",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "food"},
		}
		require.NoError(t, s.ACLPolicySet(203, policy))

		policy = &structs.ACLPolicy{
			ID:             testPolicyID_D,
			Name:           "test-policy2",
			Rules:          `acl = "write"`,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}
		require.NoError(t, s.ACLPolicySet(204, policy))

		// list the entries in the default namespace
		idx, policies, err := s.ACLPolicyList(nil, nil)
		require.NoError(t, err)
		require.Equal(t, uint64(204), idx)
		// the 2 we added + global-management
		require.Len(t, policies, 3)
		for _, p := range policies {
			require.Equal(t, "default", p.NamespaceOrDefault())
		}

		// list the entries in the foo namespace
		idx, policies, err = s.ACLPolicyList(nil, &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Equal(t, uint64(202), idx)
		// this should NOT return the namespace from the "food" namespace
		require.Len(t, policies, 2)
		for _, p := range policies {
			require.Equal(t, "foo", p.NamespaceOrDefault())
		}

		// list the entries in all namespaces
		idx, policies, err = s.ACLPolicyList(nil, &acl.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.Equal(t, uint64(204), idx)
		require.Len(t, policies, 6)
		nsCounts := make(map[string]int)
		for _, p := range policies {
			count := nsCounts[p.NamespaceOrDefault()]
			count += 1
			nsCounts[p.NamespaceOrDefault()] = count
		}

		require.Equal(t, 3, nsCounts["default"])
		require.Equal(t, 2, nsCounts["foo"])
		require.Equal(t, 1, nsCounts["food"])
	})
}

func TestACLRole_Enterprise(t *testing.T) {
	t.Parallel()

	// cant set a role in a non-existent namespace
	t.Run("invalid-namespace", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}

		err := s.ACLRoleSet(200, role)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"bar\" does not exist")
	})

	// namespace changes not allowed
	t.Run("namespace-change", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLRoleSet(200, role))

		role = &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		err := s.ACLRoleSet(200, role)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL role's namespace is not permitted")
	})

	// this test is meant to test the basic setting/getting of namespaced roles
	t.Run("basic", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLRoleSet(200, role))

		// retrieval by id shouldn't need a namespace
		idx, rrole, err := s.ACLRoleGetByID(nil, testRoleID_A, nil)
		require.NoError(t, err)
		require.NotNil(t, rrole)
		require.Equal(t, uint64(200), idx)
		require.Equal(t, "test-role", rrole.Name)
		require.Equal(t, "foo", rrole.EnterpriseMeta.Namespace)

		// use default namespace - shouldn't be found
		_, rrole, err = s.ACLRoleGetByName(nil, "test-role", nil)
		require.NoError(t, err)
		require.Nil(t, rrole)

		// use actual namespace - should be found
		_, rrole, err = s.ACLRoleGetByName(nil, "test-role", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, rrole)
		require.Equal(t, testRoleID_A, rrole.ID)
	})

	// This test is meant to test out that roles names only must be unique within
	// a single namespace and that each namespace also gets its own index entry
	t.Run("duplicate-names", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLRoleSet(200, role))

		role = &structs.ACLRole{
			ID:   testRoleID_B,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		// This shouldn't error because names must only be unique within a namespace
		require.NoError(t, s.ACLRoleSet(300, role))

		idx, rrole, err := s.ACLRoleGetByID(nil, testRoleID_A, nil)
		require.NoError(t, err)
		require.NotNil(t, rrole)
		require.Equal(t, uint64(200), idx)

		idx, rrole, err = s.ACLRoleGetByID(nil, testRoleID_B, nil)
		require.NoError(t, err)
		require.NotNil(t, rrole)
		require.Equal(t, uint64(300), idx)

		idx, rrole, err = s.ACLRoleGetByID(nil, testRoleID_C, nil)
		require.NoError(t, err)
		require.Nil(t, rrole)
		require.Equal(t, uint64(300), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()
		require.Equal(t, uint64(200), aclRoleMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "foo"}))
		require.Equal(t, uint64(300), aclRoleMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "default"}))
	})

	// this test ensures deletions by id and name work for namespaced roles
	// including when names are duplicated between namespaces.
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLRoleSet(200, role))

		role = &structs.ACLRole{
			ID:   testRoleID_B,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		// This shouldn't error because names must only be unique within a namespace
		require.NoError(t, s.ACLRoleSet(300, role))

		// Delete from the foo namespace (should not delete the one in the default namespace)
		require.NoError(t, s.ACLRoleDeleteByName(400, "test-role", &acl.EnterpriseMeta{Namespace: "foo"}))
		// ensure the role is gone
		_, rrole, err := s.ACLRoleGetByName(nil, "test-role", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, rrole)
		// ensure we cannot get it by id either
		_, rrole, err = s.ACLRoleGetByID(nil, testRoleID_A, nil)
		require.NoError(t, err)
		require.Nil(t, rrole)
		// ensure the one in the default ns is still here
		_, rrole, err = s.ACLRoleGetByName(nil, "test-role", &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.NotNil(t, rrole)
		require.Equal(t, "default", rrole.Namespace)

		// delete by id in the default ns
		require.NoError(t, s.ACLRoleDeleteByID(500, testRoleID_B, nil))
		// ensure we cannot retrieve by name
		_, rrole, err = s.ACLRoleGetByName(nil, "test-role", &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.Nil(t, rrole)
		// ensure we cannot retrieve by id
		_, rrole, err = s.ACLRoleGetByID(nil, testRoleID_B, nil)
		require.NoError(t, err)
		require.Nil(t, rrole)
	})

	// this test is meant to test listing roles within an individual namespace
	// as well as listing roles in all namespaces.
	t.Run("list", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLRoleSet(200, role))

		role = &structs.ACLRole{
			ID:   testRoleID_B,
			Name: "test-role",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		// This shouldn't error because names must only be unique within a namespace
		require.NoError(t, s.ACLRoleSet(201, role))

		role = &structs.ACLRole{
			ID:   testRoleID_C,
			Name: "test-role2",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLRoleSet(202, role))

		role = &structs.ACLRole{
			ID:   testRoleID_E,
			Name: "test-role2",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "food",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "food"},
		}

		require.NoError(t, s.ACLRoleSet(203, role))

		role = &structs.ACLRole{
			ID:   testRoleID_D,
			Name: "test-role2",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "foo",
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		// This shouldn't error because names must only be unique within a namespace
		require.NoError(t, s.ACLRoleSet(204, role))

		// list the entries in the default namespace
		idx, roles, err := s.ACLRoleList(nil, "", nil)
		require.NoError(t, err)
		require.Equal(t, uint64(204), idx)
		require.Len(t, roles, 2)
		for _, r := range roles {
			require.Equal(t, "default", r.NamespaceOrDefault())
		}

		// list the entries in the foo namespace
		idx, roles, err = s.ACLRoleList(nil, "", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Equal(t, uint64(202), idx)
		// this should NOT include the role in the "food" namespace
		require.Len(t, roles, 2)
		for _, r := range roles {
			require.Equal(t, "foo", r.NamespaceOrDefault())
		}

		// list the entries in all namespaces
		idx, roles, err = s.ACLRoleList(nil, "", &acl.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.Equal(t, uint64(204), idx)
		require.Len(t, roles, 5)
		nsCounts := make(map[string]int)
		for _, r := range roles {
			count := nsCounts[r.NamespaceOrDefault()]
			count += 1
			nsCounts[r.NamespaceOrDefault()] = count
		}

		require.Equal(t, 2, nsCounts["default"])
		require.Equal(t, 2, nsCounts["foo"])
		require.Equal(t, 1, nsCounts["food"])
	})

	// this test ensures that a role can only be linked to policies within the same namespace as itself.
	t.Run("policy-link-ns-validation", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: structs.ACLPolicyGlobalManagementID,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		err := s.ACLRoleSet(200, role)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such policy with ID")

		role = &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: structs.ACLPolicyGlobalManagementID,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		err = s.ACLRoleSet(200, role)
		require.NoError(t, err)
	})

	// this test ensures roles can be listed by linked policies
	t.Run("list-policy", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntPolicies(t, s)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "test-role",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: testPolicyID_A,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, s.ACLRoleSet(200, role))

		role = &structs.ACLRole{
			ID:   testRoleID_B,
			Name: "test-role2",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: testPolicyID_A,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, s.ACLRoleSet(201, role))

		role = &structs.ACLRole{
			ID:   testRoleID_C,
			Name: "test-role3",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: testPolicyID_B,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, s.ACLRoleSet(202, role))

		role = &structs.ACLRole{
			ID:   testRoleID_D,
			Name: "test-role",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: testPolicyID_C,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}
		require.NoError(t, s.ACLRoleSet(203, role))

		role = &structs.ACLRole{
			ID:   testRoleID_E,
			Name: "test-role2",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: testPolicyID_C,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}
		require.NoError(t, s.ACLRoleSet(204, role))

		role = &structs.ACLRole{
			ID:   testRoleID_F,
			Name: "test-role3",
			Policies: []structs.ACLRolePolicyLink{
				{
					ID: testPolicyID_D,
				},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}
		require.NoError(t, s.ACLRoleSet(205, role))

		// Should not be able to list by policy with wildcard
		_, _, err := s.ACLRoleList(nil, testPolicyID_A, &acl.EnterpriseMeta{Namespace: "*"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "cannot query using wildcard namespace")

		// list the entries in the default namespace
		idx, roles, err := s.ACLRoleList(nil, testPolicyID_C, &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.Equal(t, uint64(205), idx)
		require.Len(t, roles, 2)
		for _, r := range roles {
			require.Equal(t, "default", r.NamespaceOrDefault())
		}

		// list the entries in the foo namespace
		idx, roles, err = s.ACLRoleList(nil, testPolicyID_A, &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Equal(t, uint64(202), idx)
		require.Len(t, roles, 2)
		for _, r := range roles {
			require.Equal(t, "foo", r.NamespaceOrDefault())
		}
	})
}

func TestACLAuthMethod_Enterprise(t *testing.T) {
	t.Parallel()

	// no non-existent namespaces
	t.Run("invalid-namespace", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		method := structs.ACLAuthMethod{
			Name:           "test",
			Type:           "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}

		err := s.ACLAuthMethodSet(200, &method)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"bar\" does not exist")
	})

	// this test is meant to test the basic setting/getting of namespaced auth methods
	t.Run("basic", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		method := &structs.ACLAuthMethod{
			Name:           "test-auth",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLAuthMethodSet(200, method))

		// use default namespace - shouldn't be found
		_, rmethod, err := s.ACLAuthMethodGetByName(nil, "test-auth", nil)
		require.NoError(t, err)
		require.Nil(t, rmethod)

		// use actual namespace - should be found
		_, rmethod, err = s.ACLAuthMethodGetByName(nil, "test-auth", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, rmethod)
		require.Equal(t, "test-auth", rmethod.Name)
	})

	// This test is meant to test out that auth method names only must be unique within
	// a single namespace and that each namespace also gets its own index entry
	t.Run("duplicate-names", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		method := &structs.ACLAuthMethod{
			Name:           "test-auth",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLAuthMethodSet(200, method))

		method = &structs.ACLAuthMethod{
			Name:           "test-auth",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		require.NoError(t, s.ACLAuthMethodSet(300, method))

		idx, rmethod, err := s.ACLAuthMethodGetByName(nil, "test-auth", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, rmethod)
		require.Equal(t, uint64(200), idx)

		idx, rmethod, err = s.ACLAuthMethodGetByName(nil, "test-auth", &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.NotNil(t, rmethod)
		require.Equal(t, uint64(300), idx)

		idx, rmethod, err = s.ACLAuthMethodGetByName(nil, "test-auth", nil)
		require.NoError(t, err)
		require.NotNil(t, rmethod)
		require.Equal(t, uint64(300), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()
		require.Equal(t, uint64(200), aclAuthMethodMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "foo"}))
		require.Equal(t, uint64(300), aclAuthMethodMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "default"}))
	})

	// this test ensures deletions by name works for namespaced auth methods
	// including when names are duplicated between namespaces.
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		method := &structs.ACLAuthMethod{
			Name:           "test-auth",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLAuthMethodSet(200, method))

		method = &structs.ACLAuthMethod{
			Name:           "test-auth",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		require.NoError(t, s.ACLAuthMethodSet(300, method))

		// Delete from the foo namespace (should not delete the one in the default namespace)
		require.NoError(t, s.ACLAuthMethodDeleteByName(400, "test-auth", &acl.EnterpriseMeta{Namespace: "foo"}))
		// ensure the auth method is gone
		_, rmethod, err := s.ACLAuthMethodGetByName(nil, "test-auth", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, rmethod)
		// ensure the one in the default ns is still here
		_, rmethod, err = s.ACLAuthMethodGetByName(nil, "test-auth", &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.NotNil(t, rmethod)
		require.Equal(t, "default", rmethod.Namespace)
	})

	// this test is meant to test listing auth methods within an individual namespace
	// as well as listing auth methods in all namespaces.
	t.Run("list", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		method := &structs.ACLAuthMethod{
			Name:           "test-auth",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLAuthMethodSet(200, method))

		method = &structs.ACLAuthMethod{
			Name:           "test-auth",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		require.NoError(t, s.ACLAuthMethodSet(201, method))

		method = &structs.ACLAuthMethod{
			Name:           "test-auth2",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLAuthMethodSet(202, method))

		method = &structs.ACLAuthMethod{
			Name:           "test-auth2",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		require.NoError(t, s.ACLAuthMethodSet(203, method))

		method = &structs.ACLAuthMethod{
			Name:           "test-auth2",
			Type:           "jwt",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "food"},
		}

		require.NoError(t, s.ACLAuthMethodSet(204, method))

		// list the entries in the default namespace
		idx, methods, err := s.ACLAuthMethodList(nil, nil)
		require.NoError(t, err)
		require.Equal(t, uint64(203), idx)
		require.Len(t, methods, 2)
		for _, m := range methods {
			require.Equal(t, "default", m.NamespaceOrDefault())
		}

		// list the entries in the foo namespace
		idx, methods, err = s.ACLAuthMethodList(nil, &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Equal(t, uint64(202), idx)
		// this should NOT return the auth method in namespace "food"
		require.Len(t, methods, 2)
		for _, m := range methods {
			require.Equal(t, "foo", m.NamespaceOrDefault())
		}

		// list the entries in all namespaces
		idx, methods, err = s.ACLAuthMethodList(nil, &acl.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.Equal(t, uint64(204), idx)
		require.Len(t, methods, 5)
		nsCounts := make(map[string]int)
		for _, m := range methods {
			count := nsCounts[m.NamespaceOrDefault()]
			count += 1
			nsCounts[m.NamespaceOrDefault()] = count
		}

		require.Equal(t, 2, nsCounts["default"])
		require.Equal(t, 2, nsCounts["foo"])
		require.Equal(t, 1, nsCounts["food"])
	})
}

func TestACLBindingRule_Enterprise(t *testing.T) {
	t.Parallel()

	// no non-existent namespaces
	t.Run("invalid-namespace", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}

		err := s.ACLBindingRuleSet(200, rule)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"bar\" does not exist")
	})

	// namespace changes are not allowed.
	t.Run("namespace-change", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, s.ACLBindingRuleSet(200, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		err := s.ACLBindingRuleSet(200, rule)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL binding rule's namespace is not permitted")
	})

	// this test is meant to test the basic setting/getting of namespaced binding rules
	t.Run("basic", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(200, rule))

		// retrieval by id shouldn't need a namespace
		idx, rrule, err := s.ACLBindingRuleGetByID(nil, testBindingRuleID_A, nil)
		require.NoError(t, err)
		require.NotNil(t, rrule)
		require.Equal(t, uint64(200), idx)
		require.Equal(t, "test", rrule.AuthMethod)
		require.Equal(t, "foo", rrule.EnterpriseMeta.Namespace)
		require.Equal(t, "default", rrule.EnterpriseMeta.Partition)

		// use default namespace - shouldn't be found
		_, rrule, err = s.ACLBindingRuleGetByID(nil, testBindingRuleID_A, &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.Nil(t, rrule)

		// use actual namespace - should be found
		_, rrule, err = s.ACLBindingRuleGetByID(nil, testBindingRuleID_A, &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.NotNil(t, rrule)
		require.Equal(t, testBindingRuleID_A, rrule.ID)
	})

	// Binding rules have no names so nothing can be duplicated
	// uuids must still unique. Therefore this test is mainly to ensure
	// that per namespace indexes are being kept.
	t.Run("multi-namespace", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(200, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_B,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		require.NoError(t, s.ACLBindingRuleSet(300, rule))

		tx := s.db.Txn(false)
		defer tx.Abort()
		require.Equal(t, uint64(200), aclBindingRuleMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "foo"}))
		require.Equal(t, uint64(300), aclBindingRuleMaxIndex(tx, nil, &acl.EnterpriseMeta{Namespace: "default"}))
	})

	// this test ensures deletions by id work for namespaced binding rules
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(200, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_B,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(300, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_C,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(400, rule))

		// Delete from the foo namespace (should not delete the one in the default namespace)
		require.NoError(t, s.ACLBindingRuleDeleteByID(400, testBindingRuleID_A, &acl.EnterpriseMeta{Namespace: "foo"}))
		// ensure the role is gone
		_, rrule, err := s.ACLBindingRuleGetByID(nil, testBindingRuleID_A, &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, rrule)

		// ensure all the rules are deleted when the linked auth method is deleted
		require.NoError(t, s.ACLAuthMethodDeleteByName(500, "test", &acl.EnterpriseMeta{Namespace: "foo"}))

		// ensure all the rules is gone
		_, rrule, err = s.ACLBindingRuleGetByID(nil, testBindingRuleID_B, &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, rrule)
		_, rrule, err = s.ACLBindingRuleGetByID(nil, testBindingRuleID_C, &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Nil(t, rrule)
	})

	// this test is meant to test listing rules within an individual namespace
	// as well as listing rules in all namespaces.
	t.Run("list", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(200, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_B,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(300, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_C,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		require.NoError(t, s.ACLBindingRuleSet(400, rule))

		// list the entries in the default namespace
		idx, rules, err := s.ACLBindingRuleList(nil, "", nil)
		require.NoError(t, err)
		require.Equal(t, uint64(400), idx)
		require.Len(t, rules, 1)
		for _, r := range rules {
			require.Equal(t, "default", r.NamespaceOrDefault())
		}

		// list the entries in the foo namespace
		idx, rules, err = s.ACLBindingRuleList(nil, "", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Equal(t, uint64(300), idx)
		require.Len(t, rules, 2)
		for _, r := range rules {
			require.Equal(t, "foo", r.NamespaceOrDefault())
		}

		// list the entries in all namespaces
		idx, rules, err = s.ACLBindingRuleList(nil, "", &acl.EnterpriseMeta{Namespace: "*"})
		require.NoError(t, err)
		require.Equal(t, uint64(400), idx)
		require.Len(t, rules, 3)
		nsCounts := make(map[string]int)
		for _, r := range rules {
			count := nsCounts[r.NamespaceOrDefault()]
			count += 1
			nsCounts[r.NamespaceOrDefault()] = count
		}

		require.Equal(t, 1, nsCounts["default"])
		require.Equal(t, 2, nsCounts["foo"])
	})

	// this test ensures that a rule can only be linked to auth methods within the same namespace as itself.
	t.Run("auth-method-ns-validation", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test2",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		err := s.ACLBindingRuleSet(200, rule)
		require.Error(t, err)
		require.Contains(t, err.Error(), "auth method not found")

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test2",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		err = s.ACLBindingRuleSet(200, rule)
		require.NoError(t, err)
	})

	// this test ensures rules can be listed by linked methods
	t.Run("list-method", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)
		setupExtraEntAuthMethods(t, s)

		rule := &structs.ACLBindingRule{
			ID:             testBindingRuleID_A,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(200, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_B,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		require.NoError(t, s.ACLBindingRuleSet(300, rule))

		rule = &structs.ACLBindingRule{
			ID:             testBindingRuleID_C,
			AuthMethod:     "test",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
		}

		require.NoError(t, s.ACLBindingRuleSet(400, rule))

		// Should not be able to list by policy with wildcard
		_, _, err := s.ACLBindingRuleList(nil, "test", &acl.EnterpriseMeta{Namespace: "*"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot list binding rules by linked auth method with the wildcard namespace specifier")

		// list the entries in the default namespace
		idx, rules, err := s.ACLBindingRuleList(nil, "test", &acl.EnterpriseMeta{Namespace: "default"})
		require.NoError(t, err)
		require.Equal(t, uint64(400), idx)
		require.Len(t, rules, 1)
		for _, r := range rules {
			require.Equal(t, "default", r.NamespaceOrDefault())
		}

		// list the entries in the foo namespace
		idx, rules, err = s.ACLBindingRuleList(nil, "test", &acl.EnterpriseMeta{Namespace: "foo"})
		require.NoError(t, err)
		require.Equal(t, uint64(300), idx)
		require.Len(t, rules, 2)
		for _, r := range rules {
			require.Equal(t, "foo", r.NamespaceOrDefault())
		}
	})
}

func TestACLToken_Enterprise(t *testing.T) {
	t.Parallel()

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	barMeta := acl.EnterpriseMeta{Namespace: "bar"}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	wildcardMeta := *structs.WildcardEnterpriseMetaInDefaultPartition()

	// namespace must exist
	t.Run("invalid-namespace", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		token := &structs.ACLToken{
			SecretID:       "a381d2d6-5953-48d1-8df7-44cfb982e6b8",
			AccessorID:     "7712f266-2f86-41ab-b835-4973a55770ff",
			EnterpriseMeta: barMeta,
		}

		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"bar\" does not exist")
	})

	// cannot change namespace
	t.Run("namespace-change", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		token := &structs.ACLToken{
			SecretID:   "a381d2d6-5953-48d1-8df7-44cfb982e6b8",
			AccessorID: "7712f266-2f86-41ab-b835-4973a55770ff",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: structs.ACLPolicyGlobalManagementID,
				},
			},
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLTokenSet(200, token))

		token = &structs.ACLToken{
			SecretID:   "a381d2d6-5953-48d1-8df7-44cfb982e6b8",
			AccessorID: "7712f266-2f86-41ab-b835-4973a55770ff",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: structs.ACLPolicyGlobalManagementID,
				},
			},
			EnterpriseMeta: fooMeta,
		}

		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL token's namespace is not permitted")
	})

	// basic setting a token into a non-default namespace and then retrieving
	t.Run("basic", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		secret := "d8cbaa6f-e4d2-416d-b309-1aa5d242a6bb"
		accessor := "8a60226b-5d15-40e6-9a52-8ca9dccf7a70"

		token := &structs.ACLToken{
			SecretID:   secret,
			AccessorID: accessor,
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			EnterpriseMeta: fooMeta,
		}
		require.NoError(t, s.ACLTokenSet(200, token))

		// retrieval by id shouldn't need a namespace
		idx, rtoken, err := s.ACLTokenGetBySecret(nil, secret, nil)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, uint64(200), idx)
		require.Equal(t, accessor, rtoken.AccessorID)
		require.Equal(t, "foo", rtoken.EnterpriseMeta.Namespace)

		idx, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor, nil)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, uint64(200), idx)
		require.Equal(t, secret, rtoken.SecretID)
		require.Equal(t, "foo", rtoken.EnterpriseMeta.Namespace)

		// use default namespace - shouldn't be found
		_, rtoken, err = s.ACLTokenGetBySecret(nil, secret, &defaultMeta)
		require.NoError(t, err)
		require.Nil(t, rtoken)
		_, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor, &defaultMeta)
		require.NoError(t, err)
		require.Nil(t, rtoken)

		// use actual namespace - should be found
		_, rtoken, err = s.ACLTokenGetBySecret(nil, secret, &fooMeta)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, accessor, rtoken.AccessorID)
		_, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor, &fooMeta)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, secret, rtoken.SecretID)
	})

	// tests that tokens within a namespace can be deleted. Also tests that deleting an authmethod
	// in one namespace deletes all the associated tokens.
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		method := &structs.ACLAuthMethod{
			Name:           "test",
			Type:           "jwt",
			EnterpriseMeta: defaultMeta,
		}

		require.NoError(t, s.ACLAuthMethodSet(200, method))

		secret1 := "372a39fc-2826-4aa5-9ff3-7b173434b4cd"
		accessor1 := "c3fdf47e-d4f9-43d7-a63a-be36fde0928e"
		secret2 := "2ef04796-f44e-4915-9f41-d4cee183227e"
		accessor2 := "d159fcd3-0a69-42eb-849f-f8826a7cb7b3"

		token := &structs.ACLToken{
			SecretID:   secret1,
			AccessorID: accessor1,
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			EnterpriseMeta: fooMeta,
		}
		require.NoError(t, s.ACLTokenSet(200, token))

		token = &structs.ACLToken{
			SecretID:   secret2,
			AccessorID: accessor2,
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			AuthMethod:     "test",
			Local:          true,
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLTokenSet(300, token))

		require.NoError(t, s.ACLTokenDeleteByAccessor(400, accessor1, &fooMeta))
		// ensure its gone - use nil for ent meta to retrieve from any namespace
		_, rtoken, err := s.ACLTokenGetByAccessor(nil, accessor1, nil)
		require.NoError(t, err)
		require.Nil(t, rtoken)

		// ensure all the tokens are deleted when the linked auth method is deleted
		require.NoError(t, s.ACLAuthMethodDeleteByName(500, "test", &defaultMeta))

		// ensure all the tokens is gone
		_, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor2, nil)
		require.NoError(t, err)
		require.Nil(t, rtoken)
	})

	// test for all the listing functionality
	t.Run("list", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		// insert a bunch of stuff.
		policies := []*structs.ACLPolicy{
			{
				ID:             testPolicyID_A,
				Name:           "A",
				Rules:          `operator = "read"`,
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testPolicyID_B,
				Name:           "B",
				Rules:          `operator = "read"`,
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testPolicyID_C,
				Name:           "C",
				Rules:          `operator = "read"`,
				EnterpriseMeta: defaultMeta,
			},
		}
		roles := []*structs.ACLRole{
			{
				ID:             testRoleID_A,
				Name:           "A",
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testRoleID_B,
				Name:           "B",
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testRoleID_C,
				Name:           "C",
				EnterpriseMeta: defaultMeta,
			},
		}
		authmethods := []*structs.ACLAuthMethod{
			{
				Name:           "A",
				Type:           "test",
				EnterpriseMeta: fooMeta,
			},
			{
				Name:           "B",
				Type:           "test",
				EnterpriseMeta: fooMeta,
			},
			{
				Name:           "A",
				Type:           "test",
				EnterpriseMeta: defaultMeta,
			},
		}

		require.NoError(t, s.ACLPolicyBatchSet(100, policies))
		require.NoError(t, s.ACLRoleBatchSet(101, roles, false))
		require.NoError(t, s.ACLAuthMethodBatchSet(102, authmethods))

		tokens := []*structs.ACLToken{
			{
				AccessorID: "e7c6ee2b-d111-4d0f-beb3-4aab0cfe50e7",
				SecretID:   "612fc9ef-406d-4155-aa68-b3e07c7ec411",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_A,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_A,
					},
				},
				AuthMethod: "A",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "foo",
				},
				EnterpriseMeta: fooMeta,
			},
			{
				AccessorID: "8fffaaa0-cc88-42d7-a051-a40e1dc2d9bc",
				SecretID:   "0a0289db-00a0-4862-801e-10a4addc0dbd",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_B,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_B,
					},
				},
				AuthMethod: "B",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "foo",
				},
				Local:          true,
				EnterpriseMeta: fooMeta,
			},
			{
				AccessorID: "561888fd-1b77-410b-acf0-d65b8fc10eda",
				SecretID:   "a1e3b7d3-a734-4e3c-a9be-6fdb91c8e9c7",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_C,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_C,
					},
				},
				AuthMethod: "A",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "default",
				},
				Local:          true,
				EnterpriseMeta: defaultMeta,
			},
			{
				AccessorID: "d4e6430e-3816-4a5a-ba0d-eaac5b4d71e0",
				SecretID:   "6a799f9d-6290-4a93-83b2-eec33953008a",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_B,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_B,
					},
				},
				AuthMethod: "A",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "default",
				},
				Local:          false,
				EnterpriseMeta: fooMeta,
			},
		}
		// we want these to have different indexes to be able to test out the per-namespace indexing.
		maxIndices := make(map[string]uint64)
		var baseIdx uint64 = 200
		var maxIdx uint64
		for i, token := range tokens {
			idx := baseIdx + uint64(i)
			require.NoError(t, s.ACLTokenSet(idx, token))
			maxIndices[token.NamespaceOrDefault()] = idx
			maxIdx = idx
		}

		// tests listing tokens from all namespaces at once.
		t.Run("all", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "", nil, &wildcardMeta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			// includes the anonymous token
			require.Len(t, tokens, 5)
		})

		// tests listing tokens from a single namespace
		t.Run("namespace", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["foo"], idx)
			require.Len(t, tokens, 3)
		})

		// tests listing tokens by policy within a namespace
		t.Run("policy", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, testPolicyID_A, "", "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["foo"], idx)
			require.Len(t, tokens, 1)
		})

		// tests that you cannot use a wildcard ns and a policy for listing
		t.Run("policy-wildcard", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			_, _, err := s.ACLTokenList(nil, true, true, testPolicyID_A, "", "", nil, &wildcardMeta)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list tokens by linked policy")
		})

		// tests listing tokens by role within a namespace
		t.Run("role", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", testRoleID_A, "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["foo"], idx)
			require.Len(t, tokens, 1)
		})

		// tests that you cannot use a wildcard ns and a role for listing
		t.Run("role-wildcard", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			_, _, err := s.ACLTokenList(nil, true, true, "", testRoleID_A, "", nil, &wildcardMeta)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list tokens by linked role")
		})

		// tests that you cannot use a wildcard ns and a serviceName for listing
		t.Run("serviceName-wildcard", func(t *testing.T) {
			t.Parallel()
			_, _, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
				Local:          true,
				Global:         true,
				ServiceName:    "something",
				EnterpriseMeta: &wildcardMeta,
			})

			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list tokens by service-name")
		})

		// tests listing tokens by an authmethod within a namespace
		t.Run("authmethod-default", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "A", nil, &fooMeta)
			require.NoError(t, err)
			// still only considering tokens from the foo namespace so we shouldn't consider the default token insertion.
			require.Equal(t, maxIndices["foo"], idx)
			require.Len(t, tokens, 1)
			require.Equal(t, pbnamespace.DefaultName, tokens[0].AuthMethodNamespace)
			require.Equal(t, "foo", tokens[0].NamespaceOrDefault())
		})

		// tests listing tokens by an authmethod within a namespace
		t.Run("authmethod-foo", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "A", &fooMeta, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["foo"], idx)
			require.Len(t, tokens, 1)
			require.Equal(t, "foo", tokens[0].AuthMethodNamespace)
			require.Equal(t, "foo", tokens[0].NamespaceOrDefault())
		})

		// tests that you can use a wildcard ns and an auth method for listing
		// Note that we still will not allow using a wildcard for the authmethods ent meta
		t.Run("method-wildcard", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "A", &defaultMeta, &wildcardMeta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			require.Len(t, tokens, 2)

			switch tokens[0].AccessorID {
			case "d4e6430e-3816-4a5a-ba0d-eaac5b4d71e0":
				require.Equal(t, "foo", tokens[0].NamespaceOrDefault())
				require.Equal(t, "561888fd-1b77-410b-acf0-d65b8fc10eda", tokens[1].AccessorID)
				require.Equal(t, "default", tokens[1].NamespaceOrDefault())
			case "561888fd-1b77-410b-acf0-d65b8fc10eda":
				require.Equal(t, "default", tokens[0].NamespaceOrDefault())
				require.Equal(t, "d4e6430e-3816-4a5a-ba0d-eaac5b4d71e0", tokens[1].AccessorID)
				require.Equal(t, "foo", tokens[1].NamespaceOrDefault())
			default:
				require.Fail(t, "Unexpected token: %+v", tokens[0])
			}
		})

		// tests listing tokens by locality within a namespace
		t.Run("local", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, false, "", "", "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["foo"], idx)
			require.Len(t, tokens, 1)

			// nolint:staticcheck
			idx, tokens, err = s.ACLTokenList(nil, false, true, "", "", "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["foo"], idx)
			require.Len(t, tokens, 2)
		})

		// tests that you can list tokens by locality with a wildcard namespace
		t.Run("local-wildcard", func(t *testing.T) {
			t.Parallel()
			// 1 from each namespace
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, false, "", "", "", nil, &wildcardMeta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			require.Len(t, tokens, 2)

			// anonymous token is one global token + the one we created in this test
			// nolint:staticcheck
			idx, tokens, err = s.ACLTokenList(nil, false, true, "", "", "", nil, &wildcardMeta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			require.Len(t, tokens, 3)
		})
	})

	// this tests that linking a token to a policy in a different namespace will fail
	t.Run("validate-policy", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		policy := &structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "policyA",
			Rules:          `operator = "read"`,
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLPolicySet(100, policy))

		token := &structs.ACLToken{
			SecretID:   "fe2fd2fd-3e97-4fff-8722-be28006e57a3",
			AccessorID: "b8a52468-e233-4899-9f64-269fc8473f02",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: testPolicyID_A,
				},
			},
			EnterpriseMeta: fooMeta,
		}
		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such policy with ID")
	})

	// this tests that linking a token to a role in a different namespace will fail
	t.Run("validate-role", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "roleA",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLRoleSet(100, role))

		token := &structs.ACLToken{
			SecretID:   "6ee101b2-807f-43e0-967b-228447bd4879",
			AccessorID: "9c2f4bb2-dac9-4a88-8d52-3d7a17eb933e",
			Roles: []structs.ACLTokenRoleLink{
				{
					ID: testRoleID_A,
				},
			},
			EnterpriseMeta: fooMeta,
		}
		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such role with ID")
	})

	// this tests that associating a token with an authmethod in a different namespace will fail
	t.Run("validate-authmethod", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStore(t)

		method := &structs.ACLAuthMethod{
			Name:           "foo",
			Type:           "test",
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLAuthMethodSet(100, method))

		token := &structs.ACLToken{
			SecretID:   "e5665d5b-021a-4164-b664-425e89105179",
			AccessorID: "2bb0b569-a51a-452a-873c-c709ef1fd175",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			AuthMethod:                  "foo",
			ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{AuthMethodNamespace: "foo"},
			EnterpriseMeta:              fooMeta,
		}
		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such auth method with Name")

	})
}
func testEntACLStateStorePartition(t *testing.T) *Store {
	s := testStateStore(t)
	setupGlobalManagement(t, s)
	setupAnonymous(t, s)

	// Insert the default Partition
	if err := s.PartitionWrite(100, &pbpartition.Partition{Name: pbpartition.DefaultName}); err != nil {
		t.Fatalf("err: %s", err)
	}

	if err := s.PartitionWrite(101, &pbpartition.Partition{Name: "team-foo"}); err != nil {
		t.Fatalf("err: %s", err)
	}
	err := s.NamespaceWrite(124, &pbnamespace.Namespace{Name: "foo"}, true)
	require.NoError(t, err)
	err = s.NamespaceWrite(125, &pbnamespace.Namespace{Name: "foo", Partition: "team-foo"}, true)
	require.NoError(t, err)

	return s
}

func TestACLToken_Enterprise_partition(t *testing.T) {
	t.Parallel()

	fooMeta := acl.EnterpriseMeta{Partition: "team-foo"}
	fooTeamFooMeta := acl.EnterpriseMeta{Namespace: "foo", Partition: "team-foo"}
	barMeta := acl.EnterpriseMeta{Partition: "team-bar"}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	wildcardMeta := *structs.WildcardEnterpriseMetaInDefaultPartition()
	wildcardMeta.Partition = "team-foo"

	// namespace must exist
	t.Run("invalid-namespace", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		token := &structs.ACLToken{
			SecretID:       "a381d2d6-5953-48d1-8df7-44cfb982e6b8",
			AccessorID:     "7712f266-2f86-41ab-b835-4973a55770ff",
			EnterpriseMeta: barMeta,
		}

		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Partition \"team-bar\" does not exist")
	})

	// cannot change namespace
	t.Run("partition-change", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		token := &structs.ACLToken{
			SecretID:   "a381d2d6-5953-48d1-8df7-44cfb982e6b8",
			AccessorID: "7712f266-2f86-41ab-b835-4973a55770ff",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: structs.ACLPolicyGlobalManagementID,
				},
			},
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLTokenSet(200, token))

		token = &structs.ACLToken{
			SecretID:   "a381d2d6-5953-48d1-8df7-44cfb982e6b8",
			AccessorID: "7712f266-2f86-41ab-b835-4973a55770ff",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: structs.ACLPolicyGlobalManagementID,
				},
			},
			EnterpriseMeta: fooMeta,
		}

		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Changing an ACL token's partition is not permitted")
	})

	// basic setting a token into a non-default namespace and then retrieving
	t.Run("basic", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		secret := "d8cbaa6f-e4d2-416d-b309-1aa5d242a6bb"
		accessor := "8a60226b-5d15-40e6-9a52-8ca9dccf7a70"

		token := &structs.ACLToken{
			SecretID:   secret,
			AccessorID: accessor,
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			EnterpriseMeta: fooMeta,
		}
		require.NoError(t, s.ACLTokenSet(200, token))

		// retrieval by id shouldn't need a namespace
		idx, rtoken, err := s.ACLTokenGetBySecret(nil, secret, nil)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, uint64(200), idx)
		require.Equal(t, accessor, rtoken.AccessorID)
		require.Equal(t, "team-foo", rtoken.EnterpriseMeta.Partition)

		idx, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor, nil)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, uint64(200), idx)
		require.Equal(t, secret, rtoken.SecretID)
		require.Equal(t, "team-foo", rtoken.EnterpriseMeta.Partition)

		// use default partition - shouldn't be found
		_, rtoken, err = s.ACLTokenGetBySecret(nil, secret, &defaultMeta)
		require.NoError(t, err)
		require.Nil(t, rtoken)
		_, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor, &defaultMeta)
		require.NoError(t, err)
		require.Nil(t, rtoken)

		// use actual namespace - should be found
		_, rtoken, err = s.ACLTokenGetBySecret(nil, secret, &fooMeta)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, accessor, rtoken.AccessorID)
		_, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor, &fooMeta)
		require.NoError(t, err)
		require.NotNil(t, rtoken)
		require.Equal(t, secret, rtoken.SecretID)
	})

	// tests that tokens within a namespace can be deleted. Also tests that deleting an authmethod
	// in one namespace deletes all the associated tokens.
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		method := &structs.ACLAuthMethod{
			Name:           "test",
			Type:           "jwt",
			EnterpriseMeta: defaultMeta,
		}

		require.NoError(t, s.ACLAuthMethodSet(200, method))

		secret1 := "372a39fc-2826-4aa5-9ff3-7b173434b4cd"
		accessor1 := "c3fdf47e-d4f9-43d7-a63a-be36fde0928e"
		secret2 := "2ef04796-f44e-4915-9f41-d4cee183227e"
		accessor2 := "d159fcd3-0a69-42eb-849f-f8826a7cb7b3"

		token := &structs.ACLToken{
			SecretID:   secret1,
			AccessorID: accessor1,
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			EnterpriseMeta: fooMeta,
		}
		require.NoError(t, s.ACLTokenSet(200, token))

		token = &structs.ACLToken{
			SecretID:   secret2,
			AccessorID: accessor2,
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			AuthMethod:     "test",
			Local:          true,
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLTokenSet(300, token))

		require.NoError(t, s.ACLTokenDeleteByAccessor(400, accessor1, &fooMeta))
		// ensure its gone - use nil for ent meta to retrieve from any namespace
		_, rtoken, err := s.ACLTokenGetByAccessor(nil, accessor1, nil)
		require.NoError(t, err)
		require.Nil(t, rtoken)

		// ensure all the tokens are deleted when the linked auth method is deleted
		require.NoError(t, s.ACLAuthMethodDeleteByName(500, "test", &defaultMeta))

		// ensure all the tokens is gone
		_, rtoken, err = s.ACLTokenGetByAccessor(nil, accessor2, nil)
		require.NoError(t, err)
		require.Nil(t, rtoken)
	})

	// test for all the listing functionality
	t.Run("list", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		// insert a bunch of stuff.
		policies := []*structs.ACLPolicy{
			{
				ID:             testPolicyID_A,
				Name:           "A",
				Rules:          `operator = "read"`,
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testPolicyID_B,
				Name:           "B",
				Rules:          `operator = "read"`,
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testPolicyID_C,
				Name:           "C",
				Rules:          `operator = "read"`,
				EnterpriseMeta: defaultMeta,
			},
		}
		roles := []*structs.ACLRole{
			{
				ID:             testRoleID_A,
				Name:           "A",
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testRoleID_B,
				Name:           "B",
				EnterpriseMeta: fooMeta,
			},
			{
				ID:             testRoleID_C,
				Name:           "C",
				EnterpriseMeta: defaultMeta,
			},
		}
		authmethods := []*structs.ACLAuthMethod{
			{
				Name:           "A",
				Type:           "test",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo", Partition: "team-foo"},
			},
			{
				Name:           "B",
				Type:           "test",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo", Partition: "team-foo"},
			},
			{
				Name:           "A-def",
				Type:           "test",
				EnterpriseMeta: defaultMeta,
			},
		}

		require.NoError(t, s.ACLPolicyBatchSet(100, policies))
		require.NoError(t, s.ACLRoleBatchSet(101, roles, false))
		require.NoError(t, s.ACLAuthMethodBatchSet(102, authmethods))

		tokens := []*structs.ACLToken{
			{
				AccessorID: "81969d3e-1e55-4e6f-babb-9e3b3245a275",
				SecretID:   "9c9ac051-6a4f-4fe7-a27d-06a9b616e7e3",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "s1",
					},
				},
				Local:          false,
				EnterpriseMeta: defaultMeta,
			},
			{
				AccessorID: "459a834a-f06f-4154-bb9f-bb97bb804f28",
				SecretID:   "b932dd33-c7a3-4c9c-8984-71972f48d5b1",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "s1",
					},
				},
				Local:          true,
				EnterpriseMeta: fooMeta,
			},
			{
				AccessorID: "efaa9e42-f7a3-4fd7-a53d-6665642d081f",
				SecretID:   "beff81e6-3995-4643-ada0-e1c70420f1c4",
				ServiceIdentities: []*structs.ACLServiceIdentity{
					{
						ServiceName: "s1",
					},
					{
						ServiceName: "s2",
					},
				},
				Local:          true,
				EnterpriseMeta: fooTeamFooMeta,
			},
			{
				AccessorID: "34400fa0-f4d1-c124-4af4-1f8d1e3d794d",
				SecretID:   "6dc4fcb7-d980-e142-7ebf-c83723be865f",
				TemplatedPolicies: []*structs.ACLTemplatedPolicy{
					{
						TemplateName: "builtin/service",
						TemplateVariables: &structs.ACLTemplatedPolicyVariables{
							Name: "service-1",
						},
					},
				},
				Local:          false,
				EnterpriseMeta: defaultMeta,
			},
			{
				AccessorID: "5c09afa3-e493-f208-61c0-0fcaf63286f5",
				SecretID:   "c0b54590-a9ed-85ab-8b6a-56ddbb20251b",
				TemplatedPolicies: []*structs.ACLTemplatedPolicy{
					{
						TemplateName: "builtin/service",
						TemplateVariables: &structs.ACLTemplatedPolicyVariables{
							Name: "service-1",
						},
					},
				},
				Local:          true,
				EnterpriseMeta: fooMeta,
			},
			{
				AccessorID: "bba6f849-bf0d-0300-7109-e861443a20fd",
				SecretID:   "086e8bc6-63fe-3431-86bf-b5bee32f4b2b",
				TemplatedPolicies: []*structs.ACLTemplatedPolicy{
					{
						TemplateName: "builtin/service",
						TemplateVariables: &structs.ACLTemplatedPolicyVariables{
							Name: "service-1",
						},
					},
					{
						TemplateName: "builtin/service",
						TemplateVariables: &structs.ACLTemplatedPolicyVariables{
							Name: "service-2",
						},
					},
				},
				Local:          true,
				EnterpriseMeta: fooTeamFooMeta,
			},
			{
				AccessorID: "e7c6ee2b-d111-4d0f-beb3-4aab0cfe50e7",
				SecretID:   "612fc9ef-406d-4155-aa68-b3e07c7ec411",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_A,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_A,
					},
				},
				AuthMethod: "A",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "foo",
				},
				EnterpriseMeta: fooMeta,
			},
			{
				AccessorID: "8fffaaa0-cc88-42d7-a051-a40e1dc2d9bc",
				SecretID:   "0a0289db-00a0-4862-801e-10a4addc0dbd",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_B,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_B,
					},
				},
				AuthMethod: "B",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "foo",
				},
				Local:          true,
				EnterpriseMeta: fooMeta,
			},
			{
				AccessorID: "561888fd-1b77-410b-acf0-d65b8fc10eda",
				SecretID:   "a1e3b7d3-a734-4e3c-a9be-6fdb91c8e9c7",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_C,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_C,
					},
				},
				AuthMethod: "A-def",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "default",
				},
				Local:          true,
				EnterpriseMeta: defaultMeta,
			},
			{
				AccessorID: "d4e6430e-3816-4a5a-ba0d-eaac5b4d71e0",
				SecretID:   "6a799f9d-6290-4a93-83b2-eec33953008a",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyID_B,
					},
				},
				Roles: []structs.ACLTokenRoleLink{
					{
						ID: testRoleID_B,
					},
				},
				AuthMethod: "A",
				ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{
					AuthMethodNamespace: "foo",
				},
				Local:          false,
				EnterpriseMeta: fooMeta,
			},
		}
		// we want these to have different indexes to be able to test out the per-namespace indexing.
		maxIndices := make(map[string]uint64)
		var baseIdx uint64 = 200
		var maxIdx uint64
		for i, token := range tokens {
			idx := baseIdx + uint64(i)
			err := s.ACLTokenSet(idx, token)
			require.NoError(t, err)
			maxIndices[token.PartitionOrDefault()] = idx
			maxIdx = idx
		}

		fmt.Printf("Max: %v Indices: %+v\n", maxIdx, maxIndices)

		// tests listing tokens from all namespaces at once (in default partition).
		t.Run("all", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "", nil, &wildcardMeta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			// includes the anonymous token
			require.Len(t, tokens, 7)
		})

		// tests listing tokens by policy within a namespace
		t.Run("policy", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, testPolicyID_A, "", "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["team-foo"], idx)
			require.Len(t, tokens, 1)
		})

		// tests that you cannot use a wildcard ns and a policy for listing
		t.Run("policy-wildcard", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			_, _, err := s.ACLTokenList(nil, true, true, testPolicyID_A, "", "", nil, &wildcardMeta)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list tokens by linked policy")
		})

		// tests listing tokens by role within a namespace
		t.Run("role", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", testRoleID_A, "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["team-foo"], idx)
			require.Len(t, tokens, 1)
		})

		// tests that you cannot use a wildcard ns and a role for listing
		t.Run("role-wildcard", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			_, _, err := s.ACLTokenList(nil, true, true, "", testRoleID_A, "", nil, &wildcardMeta)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list tokens by linked role")
		})

		// tests listing tokens by an authmethod within a namespace
		t.Run("authmethod-foo", func(t *testing.T) {
			t.Parallel()
			meta := acl.EnterpriseMeta{
				Partition: "team-foo",
				Namespace: "foo",
			}
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "A", &meta, &fooMeta)
			require.NoError(t, err)
			// still only considering tokens from the foo namespace so we shouldn't consider the default token insertion.
			require.Equal(t, maxIndices["team-foo"], idx)
			require.Len(t, tokens, 2)
			require.Equal(t, "foo", tokens[0].AuthMethodNamespace)
			require.Equal(t, "team-foo", tokens[0].PartitionOrDefault())
			require.Equal(t, "foo", tokens[1].AuthMethodNamespace)
			require.Equal(t, "team-foo", tokens[1].PartitionOrDefault())
		})

		// tests listing tokens by an authmethod within a namespace
		t.Run("authmethod-default", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "A-def", &defaultMeta, &defaultMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["default"], idx)
			require.Len(t, tokens, 1)
			require.Equal(t, "default", tokens[0].AuthMethodNamespace)
			require.Equal(t, "default", tokens[0].PartitionOrDefault())
		})

		// tests listing tokens by an servicename within the default namespace and partition
		t.Run("servicename-default", func(t *testing.T) {
			t.Parallel()
			idx, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
				ServiceName:    "s1",
				EnterpriseMeta: &defaultMeta,
			})
			require.NoError(t, err)
			require.Len(t, tokens, 1)
			require.Equal(t, maxIndices["default"], idx)
			require.Equal(t, "81969d3e-1e55-4e6f-babb-9e3b3245a275", tokens[0].AccessorID)
			require.Equal(t, "default", tokens[0].PartitionOrDefault())
			require.Equal(t, "default", tokens[0].NamespaceOrDefault())
		})

		// tests listing tokens by an servicename within a non-default partition and the default namespace
		t.Run("servicename-team-foo", func(t *testing.T) {
			t.Parallel()
			idx, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
				ServiceName:    "s1",
				EnterpriseMeta: &fooMeta,
			})
			require.NoError(t, err)
			require.Len(t, tokens, 1)
			require.Equal(t, maxIndices["team-foo"], idx)
			require.Equal(t, "459a834a-f06f-4154-bb9f-bb97bb804f28", tokens[0].AccessorID)
			require.Equal(t, "team-foo", tokens[0].PartitionOrDefault())
			require.Equal(t, "default", tokens[0].NamespaceOrDefault())
		})

		// tests listing tokens by an servicename within a non-default partition and a non-default namespace
		t.Run("servicename-team-foo-foo", func(t *testing.T) {
			t.Parallel()
			// The token has two service names, so it should be possible to fetch with either.
			for _, name := range []string{"s1", "s2"} {
				_, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
					ServiceName:    name,
					EnterpriseMeta: &fooTeamFooMeta,
				})
				require.NoError(t, err)
				require.Len(t, tokens, 1)
				require.Equal(t, "efaa9e42-f7a3-4fd7-a53d-6665642d081f", tokens[0].AccessorID)
				require.Equal(t, "team-foo", tokens[0].PartitionOrDefault())
				require.Equal(t, "foo", tokens[0].NamespaceOrDefault())
			}
			// Ensure we do not select a token when no name match exists.
			_, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
				ServiceName:    "s3",
				EnterpriseMeta: &fooTeamFooMeta,
			})
			require.NoError(t, err)
			require.Len(t, tokens, 0)
		})

		// tests listing tokens by a service name within the default namespace and partition (for templated policies)
		t.Run("servicename-default-templated-policy", func(t *testing.T) {
			t.Parallel()
			idx, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
				ServiceName:    "service-1",
				EnterpriseMeta: &defaultMeta,
			})
			require.NoError(t, err)
			require.Len(t, tokens, 1)
			require.Equal(t, maxIndices["default"], idx)
			require.Equal(t, "34400fa0-f4d1-c124-4af4-1f8d1e3d794d", tokens[0].AccessorID)
			require.Equal(t, "default", tokens[0].PartitionOrDefault())
			require.Equal(t, "default", tokens[0].NamespaceOrDefault())
		})

		// tests listing tokens by a service name within a non-default partition and the default namespace (for templated policies)
		t.Run("servicename-team-foo-templated-policy", func(t *testing.T) {
			t.Parallel()
			idx, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
				ServiceName:    "service-1",
				EnterpriseMeta: &fooMeta,
			})
			require.NoError(t, err)
			require.Len(t, tokens, 1)
			require.Equal(t, maxIndices["team-foo"], idx)
			require.Equal(t, "5c09afa3-e493-f208-61c0-0fcaf63286f5", tokens[0].AccessorID)
			require.Equal(t, "team-foo", tokens[0].PartitionOrDefault())
			require.Equal(t, "default", tokens[0].NamespaceOrDefault())
		})

		// tests listing tokens by an servicename within a non-default partition and a non-default namespace
		t.Run("servicename-team-foo-foo-templated-policy", func(t *testing.T) {
			t.Parallel()
			// The token has two service names, so it should be possible to fetch with either.
			for _, name := range []string{"service-1", "service-2"} {
				_, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
					ServiceName:    name,
					EnterpriseMeta: &fooTeamFooMeta,
				})
				require.NoError(t, err)
				require.Len(t, tokens, 1)
				require.Equal(t, "bba6f849-bf0d-0300-7109-e861443a20fd", tokens[0].AccessorID)
				require.Equal(t, "team-foo", tokens[0].PartitionOrDefault())
				require.Equal(t, "foo", tokens[0].NamespaceOrDefault())
			}
			// Ensure we do not select a token when no name match exists.
			_, tokens, err := s.ACLTokenListWithParameters(nil, ACLTokenListParameters{
				ServiceName:    "service-3",
				EnterpriseMeta: &fooTeamFooMeta,
			})
			require.NoError(t, err)
			require.Len(t, tokens, 0)
		})

		// tests that you can use a wildcard ns and an auth method for listing
		// Note that we still will not allow using a wildcard for the authmethods ent meta
		t.Run("method-wildcard", func(t *testing.T) {
			t.Parallel()
			authmeta := acl.EnterpriseMeta{Partition: "team-foo", Namespace: "foo"}
			meta := acl.EnterpriseMeta{Partition: "team-foo", Namespace: "*"}
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, true, "", "", "A", &authmeta, &meta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			require.Len(t, tokens, 2)

			expectedTokens := []string{"e7c6ee2b-d111-4d0f-beb3-4aab0cfe50e7", "d4e6430e-3816-4a5a-ba0d-eaac5b4d71e0"}
			for i, token := range tokens {
				require.Equal(t, "team-foo", token.PartitionOrDefault())
				require.Equal(t, expectedTokens[i], token.AccessorID)
				require.Equal(t, "default", token.NamespaceOrDefault())
			}
		})

		// tests listing tokens by locality within a namespace
		t.Run("local", func(t *testing.T) {
			t.Parallel()
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, false, "", "", "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["team-foo"], idx)
			require.Len(t, tokens, 3)
			for _, token := range tokens {
				require.Contains(t, []string{"459a834a-f06f-4154-bb9f-bb97bb804f28", "8fffaaa0-cc88-42d7-a051-a40e1dc2d9bc", "5c09afa3-e493-f208-61c0-0fcaf63286f5"}, token.AccessorID)
			}

			// nolint:staticcheck
			idx, tokens, err = s.ACLTokenList(nil, false, true, "", "", "", nil, &fooMeta)
			require.NoError(t, err)
			require.Equal(t, maxIndices["team-foo"], idx)
			require.Len(t, tokens, 2)
			for _, token := range tokens {
				require.Contains(t, []string{"e7c6ee2b-d111-4d0f-beb3-4aab0cfe50e7", "d4e6430e-3816-4a5a-ba0d-eaac5b4d71e0"}, token.AccessorID)
			}
		})

		// tests that you can list tokens by locality with a wildcard namespace
		t.Run("local-wildcard", func(t *testing.T) {
			t.Parallel()
			// 1 from each namespace
			// nolint:staticcheck
			idx, tokens, err := s.ACLTokenList(nil, true, false, "", "", "", nil, &wildcardMeta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			require.Len(t, tokens, 5)
			for _, token := range tokens {
				require.Contains(t, []string{
					"8fffaaa0-cc88-42d7-a051-a40e1dc2d9bc",
					"efaa9e42-f7a3-4fd7-a53d-6665642d081f",
					"459a834a-f06f-4154-bb9f-bb97bb804f28",
					"5c09afa3-e493-f208-61c0-0fcaf63286f5",
					"bba6f849-bf0d-0300-7109-e861443a20fd",
				}, token.AccessorID)
			}

			// anonymous token is one global token + the one we created in this test
			// nolint:staticcheck
			idx, tokens, err = s.ACLTokenList(nil, false, true, "", "", "", nil, &wildcardMeta)
			require.NoError(t, err)
			require.Equal(t, maxIdx, idx)
			require.Len(t, tokens, 2)
		})
	})

	// this tests that linking a token to a policy in a different namespace will fail
	t.Run("validate-policy", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		policy := &structs.ACLPolicy{
			ID:             testPolicyID_A,
			Name:           "policyA",
			Rules:          `operator = "read"`,
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLPolicySet(100, policy))

		token := &structs.ACLToken{
			SecretID:   "fe2fd2fd-3e97-4fff-8722-be28006e57a3",
			AccessorID: "b8a52468-e233-4899-9f64-269fc8473f02",
			Policies: []structs.ACLTokenPolicyLink{
				{
					ID: testPolicyID_A,
				},
			},
			EnterpriseMeta: fooMeta,
		}
		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such policy with ID")
	})

	// this tests that linking a token to a role in a different namespace will fail
	t.Run("validate-role", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		role := &structs.ACLRole{
			ID:   testRoleID_A,
			Name: "roleA",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLRoleSet(100, role))

		token := &structs.ACLToken{
			SecretID:   "6ee101b2-807f-43e0-967b-228447bd4879",
			AccessorID: "9c2f4bb2-dac9-4a88-8d52-3d7a17eb933e",
			Roles: []structs.ACLTokenRoleLink{
				{
					ID: testRoleID_A,
				},
			},
			EnterpriseMeta: fooMeta,
		}
		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such role with ID")
	})

	// this tests that associating a token with an authmethod in a different namespace will fail
	t.Run("validate-authmethod", func(t *testing.T) {
		t.Parallel()
		s := testEntACLStateStorePartition(t)

		method := &structs.ACLAuthMethod{
			Name:           "foo",
			Type:           "test",
			EnterpriseMeta: defaultMeta,
		}
		require.NoError(t, s.ACLAuthMethodSet(100, method))

		token := &structs.ACLToken{
			SecretID:   "e5665d5b-021a-4164-b664-425e89105179",
			AccessorID: "2bb0b569-a51a-452a-873c-c709ef1fd175",
			ServiceIdentities: []*structs.ACLServiceIdentity{
				{
					ServiceName: "bar",
				},
			},
			AuthMethod:                  "foo",
			ACLAuthMethodEnterpriseMeta: structs.ACLAuthMethodEnterpriseMeta{AuthMethodNamespace: "foo"},
			EnterpriseMeta:              fooMeta,
		}
		err := s.ACLTokenSet(200, token)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such auth method with Name")
	})
}
