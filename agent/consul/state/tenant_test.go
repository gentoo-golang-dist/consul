// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/proto/pbtenant"
	"github.com/stretchr/testify/require"
)

func insertTestTenants(t *testing.T, s *Store) {
	t.Helper()

	// expressly NOT using the TenantWrite method on the
	// state store to avoid circular dependencies in tests
	// write test requiring the ability to read and a read
	// test requiring the ability to write.
	tx := s.db.WriteTxn(0)
	defer tx.Abort()
	err := tx.Insert(tableTenant, &pbtenant.Tenant{
		Name:        "no-acls",
		CreateIndex: 4,
		ModifyIndex: 4,
	})
	require.NoError(t, err)

	err = tx.Insert(tableTenant, &pbtenant.Tenant{
		Name:        "foo",
		CreateIndex: 5,
		ModifyIndex: 5,
	})
	require.NoError(t, err)

	err = tx.Insert(tableTenant, &pbtenant.Tenant{
		Name:        "bar",
		CreateIndex: 6,
		ModifyIndex: 6,
	})
	require.NoError(t, err)

	err = tx.Insert("index", &IndexEntry{tableTenant, 6})
	require.NoError(t, err)
	tx.Commit()
}

func testTenantStore(t *testing.T) *Store {
	t.Helper()
	s := NewStateStore(nil)
	insertTestTenants(t, s)
	return s
}

func TestStateStore_Tenant_Read(t *testing.T) {
	t.Run("no-acls", func(t *testing.T) {
		s := testTenantStore(t)
		idx, tenant, err := s.TenantRead(nil, "no-acls")
		require.NoError(t, err)
		require.Equal(t, uint64(4), idx)
		require.Equal(t, "no-acls", tenant.Name)
		require.Equal(t, uint64(4), tenant.CreateIndex)
		require.Equal(t, uint64(4), tenant.ModifyIndex)
	})
}

func TestStateStore_Tenant_Write(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		s := testStateStore(t)

		err := s.TenantWrite(42, &pbtenant.Tenant{
			Name: "foo",
		})
		require.NoError(t, err)

		idx, tenant, err := s.TenantRead(nil, "foo")
		require.NoError(t, err)
		require.Equal(t, uint64(42), idx)
		require.NotNil(t, tenant)
		require.Equal(t, "foo", tenant.Name)
		require.Equal(t, uint64(42), tenant.CreateIndex)
		require.Equal(t, uint64(42), tenant.ModifyIndex)
	})

	t.Run("update", func(t *testing.T) {
		s := testStateStore(t)

		err := s.TenantWrite(42, &pbtenant.Tenant{
			Name:        "foo",
			Description: "created",
		})
		require.NoError(t, err)

		// Update the description
		err = s.TenantWrite(43, &pbtenant.Tenant{
			Name:        "foo",
			Description: "updated",
		})
		require.NoError(t, err)

		// Ensure the update took effect and raft indices got updated accordingly
		idx, tenant, err := s.TenantRead(nil, "foo")
		require.NoError(t, err)
		require.Equal(t, uint64(43), idx)
		require.NotNil(t, tenant)
		require.Equal(t, "foo", tenant.Name)
		require.Equal(t, uint64(42), tenant.CreateIndex)
		require.Equal(t, uint64(43), tenant.ModifyIndex)
	})
}

func TestStateStore_Tenant_List(t *testing.T) {
	s := testTenantStore(t)

	idx, tenants, err := s.TenantList(nil)

	require.NoError(t, err)
	require.Equal(t, uint64(6), idx)
	require.Len(t, tenants, 3)

	var tenantNames []string
	for _, tenant := range tenants {
		tenantNames = append(tenantNames, tenant.Name)
	}

	require.ElementsMatch(t, tenantNames, []string{"no-acls", "foo", "bar"})
}

// todo(kyhavlov): update for deferred deletion
func TestStateStore_Tenant_Delete(t *testing.T) {
	s := testTenantStore(t)

	err := s.TenantDelete(9, "no-acls")
	require.NoError(t, err)

	_, ns, err := s.NamespaceRead(nil, "no-acls")
	require.NoError(t, err)
	require.Nil(t, ns)
}
