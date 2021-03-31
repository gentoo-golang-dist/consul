// +build consulent

package state

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/proto/pbnamespace"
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

	err = tx.Insert(tableTenant, &pbtenant.Tenant{
		Name:        "deleted",
		DeletedAt:   &testDeletedAt,
		CreateIndex: 7,
		ModifyIndex: 7,
	})
	require.NoError(t, err)

	err = tx.Insert(tableTenant, &pbtenant.Tenant{
		Name:        "with-namespaces",
		CreateIndex: 8,
		ModifyIndex: 8,
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "namespace-1",
		CreateIndex: 9,
		ModifyIndex: 9,
		Tenant:      "with-namespaces",
	})
	require.NoError(t, err)

	err = tx.Insert(tableNamespace, &pbnamespace.Namespace{
		Name:        "namespace-2",
		CreateIndex: 10,
		ModifyIndex: 10,
		Tenant:      "with-namespaces",
	})
	require.NoError(t, err)

	err = tx.Insert("index", &IndexEntry{tableTenant, 10})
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
	t.Run("create-deleted", func(t *testing.T) {
		t.Parallel()
		s := testStateStore(t)

		err := s.TenantWrite(42, &pbtenant.Tenant{
			Name:      "deleted",
			DeletedAt: &testDeletedAt,
		})

		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot create tenant that is marked for deletion")
	})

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
	require.Equal(t, uint64(10), idx)
	require.Len(t, tenants, 5)

	var tenantNames []string
	for _, tenant := range tenants {
		tenantNames = append(tenantNames, tenant.Name)
	}

	require.ElementsMatch(t, tenantNames, []string{"no-acls", "foo", "bar", "deleted", "with-namespaces"})
}

func TestStateStore_Tenant_ListDeleted(t *testing.T) {
	s := testTenantStore(t)

	idx, tenants, err := s.TenantListDeleted(nil)

	require.NoError(t, err)
	require.Equal(t, uint64(10), idx)
	require.Len(t, tenants, 1)

	var tenantNames []string
	for _, tenant := range tenants {
		tenantNames = append(tenantNames, tenant.Name)
	}

	require.ElementsMatch(t, tenantNames, []string{"deleted"})
}

func TestStateStore_Tenant_Delete(t *testing.T) {
	t.Run("delete-without-marking", func(t *testing.T) {
		s := testTenantStore(t)

		err := s.TenantDelete(9, "no-acls")
		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot delete a tenant without first marking for deletion")
	})

	t.Run("delete-marked", func(t *testing.T) {
		s := testTenantStore(t)

		err := s.TenantDelete(9, "deleted")
		require.NoError(t, err)

		_, tenant, err := s.TenantRead(nil, "deleted")
		require.NoError(t, err)
		require.Nil(t, tenant)
	})

	t.Run("mark-namespaces-deleted", func(t *testing.T) {
		s := testTenantStore(t)

		deletedAt := time.Now().UTC()
		err := s.TenantWrite(9, &pbtenant.Tenant{
			Name:        "with-namespaces",
			DeletedAt:   &deletedAt,
			CreateIndex: 42,
			ModifyIndex: 42,
		})
		require.NoError(t, err)

		_, namespaces, err := s.NamespaceList(nil, "with-namespaces")
		require.NoError(t, err)
		require.Len(t, namespaces, 2)
		for _, ns := range namespaces {
			require.Equal(t, ns.DeletedAt.UTC(), deletedAt.UTC())
		}
	})
}
