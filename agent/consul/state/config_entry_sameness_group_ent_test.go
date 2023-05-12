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

func TestStore_Enterprise_SamenessGroup_Write(t *testing.T) {
	sg1 := &structs.SamenessGroupConfigEntry{
		Name:           "sg1",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("p2", ""),
	}
	sg2 := &structs.SamenessGroupConfigEntry{
		Name:           "sg2",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("p2", ""),
	}
	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(0, &pbpartition.Partition{Name: "p2"}))

	require.NoError(t, s.EnsureConfigEntry(1, sg1))
	require.NoError(t, s.EnsureConfigEntry(2, sg2))

	_, entry, err := s.ConfigEntry(nil, structs.SamenessGroup, sg1.Name, &sg1.EnterpriseMeta)
	require.NoError(t, err)
	require.Equal(t, sg1, entry)

	_, entry, err = s.ConfigEntry(nil, structs.SamenessGroup, sg2.Name, &sg2.EnterpriseMeta)
	require.NoError(t, err)
	require.Equal(t, sg2, entry)
}

func TestStore_Enterprise_SamenessGroup_checkSamenessGroup(t *testing.T) {
	sg := func(name, partition string, isDefault bool, memberNames ...string) *structs.SamenessGroupConfigEntry {
		var members []structs.SamenessGroupMember
		for _, n := range memberNames {
			members = append(members, structs.SamenessGroupMember{Peer: n})
		}

		c := &structs.SamenessGroupConfigEntry{
			Name:               name,
			DefaultForFailover: isDefault,
			EnterpriseMeta:     acl.NewEnterpriseMetaWithPartition(partition, ""),
			Members:            members,
		}
		return c
	}

	type op struct {
		conf      *structs.SamenessGroupConfigEntry
		delete    bool
		expectErr string
	}

	tests := map[string][]op{
		"sameness group default for failover allows updates": {
			{conf: sg("sg1", "", false)},
			{conf: sg("sg1", "", true)},
			{conf: sg("sg1", "", true, "a")},
			{conf: sg("sg1", "", false, "a")},
			{conf: sg("sg1", "", true, "a")},
			{conf: sg("sg1", "", true, "a"), delete: true},
		},
		"multiple default for failover sameness groups not allowed": {
			{conf: sg("sg1", "", true, "a")},
			{conf: sg("sg2", "", true, "b"), expectErr: "there cannot be multiple default sameness-groups in the same partition"},
			{conf: sg("sg1", "", true, "a"), delete: true},
			{conf: sg("sg2", "", true, "b")},
			{conf: sg("sg1", "", true, "a"), expectErr: "there cannot be multiple default sameness-groups in the same partition"},
		},
		"different partition default for failover sameness groups are allowed": {
			{conf: sg("sg1", "default", true, "a")},
			{conf: sg("sg2", "p2", true, "a")},
		},
	}
	for name, ops := range tests {
		t.Run(name, func(t *testing.T) {
			s := testStateStore(t)
			require.NoError(t, s.PartitionWrite(0, &pbpartition.Partition{Name: "p2"}))
			for _, op := range ops {
				var err error
				// Perform the op
				if op.delete {
					s.DeleteConfigEntry(0, structs.SamenessGroup, op.conf.Name, &op.conf.EnterpriseMeta)
				} else {
					err = s.EnsureConfigEntry(0, op.conf)
				}
				// Assert the error state
				if op.expectErr == "" {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, op.expectErr)
					continue
				}
				// Check the data
				_, got, err := s.ConfigEntry(nil, structs.SamenessGroup, op.conf.Name, &op.conf.EnterpriseMeta)
				require.NoError(t, err)
				if op.delete {
					require.Nil(t, got)
				} else {
					require.Equal(t, op.conf, got)
				}
			}
		})
	}
}

func TestStore_Enterprise_SamenessGroup_getDefaultSamenessGroup(t *testing.T) {
	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(0, &pbpartition.Partition{Name: "p2"}))

	doTxn := func(f func(txn WriteTxn)) {
		txn := s.db.WriteTxn(0)
		f(txn)
		defer txn.Abort()
	}

	t.Run("missing sameness-group returns nil", func(t *testing.T) {
		doTxn(func(txn WriteTxn) {
			idx, sg, err := getDefaultSamenessGroup(txn, nil, "")
			require.NoError(t, err)
			require.Nil(t, sg)
			require.Equal(t, uint64(0), idx)
		})
	})

	t.Run("non-default sameness-group returns nil", func(t *testing.T) {
		require.NoError(t, s.EnsureConfigEntry(0, &structs.SamenessGroupConfigEntry{
			Name: "sg1",
		}))
		doTxn(func(txn WriteTxn) {
			idx, sg, err := getDefaultSamenessGroup(txn, nil, "")
			require.NoError(t, err)
			require.Nil(t, sg)
			require.Equal(t, uint64(0), idx)
		})
	})

	t.Run("default sameness-group is returned", func(t *testing.T) {
		require.NoError(t, s.EnsureConfigEntry(0, &structs.SamenessGroupConfigEntry{
			Name:               "sg1",
			DefaultForFailover: true,
		}))
		doTxn(func(txn WriteTxn) {
			idx, sg, err := getDefaultSamenessGroup(txn, nil, "")
			require.NoError(t, err)
			require.Equal(t, uint64(0), idx)
			require.Equal(t, &structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				DefaultForFailover: true,
			}, sg)
		})
	})

	t.Run("default sameness-group is returned for a non-default-partition", func(t *testing.T) {
		require.NoError(t, s.EnsureConfigEntry(0, &structs.SamenessGroupConfigEntry{
			Name:               "sg2",
			DefaultForFailover: true,
			EnterpriseMeta:     acl.NewEnterpriseMetaWithPartition("p2", ""),
		}))
		doTxn(func(txn WriteTxn) {
			// Check non-default partition.
			idx, sg, err := getDefaultSamenessGroup(txn, nil, "p2")
			require.NoError(t, err)
			require.Equal(t, uint64(0), idx)
			require.Equal(t, &structs.SamenessGroupConfigEntry{
				Name:               "sg2",
				DefaultForFailover: true,
				EnterpriseMeta:     acl.NewEnterpriseMetaWithPartition("p2", ""),
			}, sg)

			// Check default partition.
			idx, sg, err = getDefaultSamenessGroup(txn, nil, "")
			require.NoError(t, err)
			require.Equal(t, uint64(0), idx)
			require.Equal(t, &structs.SamenessGroupConfigEntry{
				Name:               "sg1",
				DefaultForFailover: true,
			}, sg)
		})
	})
}
