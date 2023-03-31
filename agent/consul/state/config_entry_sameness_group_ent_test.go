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
	sg := func(name, partition string, isDefault, hasMembers bool) *structs.SamenessGroupConfigEntry {
		c := &structs.SamenessGroupConfigEntry{
			Name:           name,
			IsDefault:      isDefault,
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition, ""),
		}
		if hasMembers {
			c.Members = []structs.SamenessGroupMember{
				{Peer: "p1"},
			}
		}
		return c
	}

	type op struct {
		conf      *structs.SamenessGroupConfigEntry
		delete    bool
		expectErr string
	}

	tests := map[string][]op{
		"sameness group isDefault allows updates": {
			{conf: sg("sg1", "", false, false)},
			{conf: sg("sg1", "", true, false)},
			{conf: sg("sg1", "", true, true)},
			{conf: sg("sg1", "", false, true)},
			{conf: sg("sg1", "", true, true)},
			{conf: sg("sg1", "", true, true), delete: true},
		},
		"multiple isDefault sameness groups not allowed": {
			{conf: sg("sg1", "", true, true)},
			{conf: sg("sg2", "", true, true), expectErr: "there cannot be multiple default sameness-groups in the same partition"},
			{conf: sg("sg1", "", true, true), delete: true},
			{conf: sg("sg2", "", true, true)},
			{conf: sg("sg1", "", true, true), expectErr: "there cannot be multiple default sameness-groups in the same partition"},
		},
		"different partition isDefault sameness groups are allowed": {
			{conf: sg("sg1", "default", true, true)},
			{conf: sg("sg2", "p2", true, true)},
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
			Name:      "sg1",
			IsDefault: true,
		}))
		doTxn(func(txn WriteTxn) {
			idx, sg, err := getDefaultSamenessGroup(txn, nil, "")
			require.NoError(t, err)
			require.Equal(t, uint64(0), idx)
			require.Equal(t, &structs.SamenessGroupConfigEntry{
				Name:      "sg1",
				IsDefault: true,
			}, sg)
		})
	})

	t.Run("default sameness-group is returned for a non-default-partition", func(t *testing.T) {
		require.NoError(t, s.EnsureConfigEntry(0, &structs.SamenessGroupConfigEntry{
			Name:           "sg2",
			IsDefault:      true,
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("p2", ""),
		}))
		doTxn(func(txn WriteTxn) {
			// Check non-default partition.
			idx, sg, err := getDefaultSamenessGroup(txn, nil, "p2")
			require.NoError(t, err)
			require.Equal(t, uint64(0), idx)
			require.Equal(t, &structs.SamenessGroupConfigEntry{
				Name:           "sg2",
				IsDefault:      true,
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("p2", ""),
			}, sg)

			// Check default partition.
			idx, sg, err = getDefaultSamenessGroup(txn, nil, "")
			require.NoError(t, err)
			require.Equal(t, uint64(0), idx)
			require.Equal(t, &structs.SamenessGroupConfigEntry{
				Name:      "sg1",
				IsDefault: true,
			}, sg)
		})
	})
}
