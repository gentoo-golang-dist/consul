// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbtenant"
)

const (
	tableTenant = "tenant"
)

func tenantTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: tableTenant,
		Indexes: map[string]*memdb.IndexSchema{
			indexID: {
				Name:         indexID,
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Name",
					Lowercase: true,
				},
			},
			"deleted": {
				Name:         "deleted",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.ConditionalIndex{
					Conditional: func(obj interface{}) (bool, error) {
						if tenant, ok := obj.(*pbtenant.Tenant); ok {
							return !tenant.IsActive(), nil
						}
						return false, nil
					},
				},
			},
		},
	}
}

func (s *Snapshot) Tenants() (memdb.ResultIterator, error) {
	return s.tx.Get(tableTenant, indexID)
}

func (r *Restore) Tenant(ns *pbtenant.Tenant) error {
	if err := r.tx.Insert(tableTenant, ns); err != nil {
		return fmt.Errorf("failed restoring tenant: %v", err)
	}

	return nil
}

func (s *Store) TenantWrite(idx uint64, ns *pbtenant.Tenant) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := tenantWriteTxn(tx, idx, ns); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) TenantRead(ws memdb.WatchSet, name string) (uint64, *pbtenant.Tenant, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return tenantReadTxn(tx, ws, name)
}

func (s *Store) TenantList(ws memdb.WatchSet) (uint64, []*pbtenant.Tenant, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return tenantListTxn(tx, ws)
}

func (s *Store) TenantDelete(idx uint64, name string) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := tenantDeleteTxn(tx, idx, name); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) TenantListDeleted(ws memdb.WatchSet) (uint64, []*pbtenant.Tenant, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return tenantListDeletedTxn(tx, ws)
}

func tenantWriteTxn(tx WriteTxn, idx uint64, tenant *pbtenant.Tenant) error {
	existingRaw, err := tx.First(tableTenant, "id", tenant.Name)
	if err != nil {
		return fmt.Errorf("failed tenant lookup: %v", err)
	}

	existing, ok := existingRaw.(*pbtenant.Tenant)
	if existingRaw != nil && !ok {
		return fmt.Errorf("invalid type %T", existingRaw)
	}

	if existing != nil {
		// prevent modifications to a Tenant marked for deletion
		if !existing.IsActive() {
			return fmt.Errorf("cannot write to tenant %q that is marked for deletion", existing.Name)
		}

		if !tenant.IsActive() {
			_, namespaces, err := namespaceListTxn(tx, nil, tenant.Name)
			if err != nil {
				return fmt.Errorf("failed namespace lookup for tenant: %v", err)
			}

			// If this tenant is being deleted, mark any namespaces within the tenant for deletion as well.
			for _, ns := range namespaces {
				if ns.DeletedAt == nil || ns.DeletedAt.IsZero() {
					var deletedNs pbnamespace.Namespace
					deletedNs = *ns
					deletedNs.DeletedAt = tenant.DeletedAt
					if err := namespaceWriteTxn(tx, idx, &deletedNs, false); err != nil {
						return fmt.Errorf("failed deleting namespace within tenant: %v", err)
					}
				}
			}
		}

		tenant.CreateIndex = existing.CreateIndex
	} else {
		// cannot create a policy while simultaneously marking for deletion
		if !tenant.IsActive() {
			return fmt.Errorf("Cannot create tenant that is marked for deletion")
		}

		tenant.CreateIndex = idx
	}

	tenant.ModifyIndex = idx

	if err := tx.Insert(tableTenant, tenant); err != nil {
		return fmt.Errorf("failed inserting tenant: %v", err)
	}
	if err := tx.Insert("index", &IndexEntry{tableTenant, idx}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	return nil
}

func tenantReadTxn(tx ReadTxn, ws memdb.WatchSet, name string) (uint64, *pbtenant.Tenant, error) {
	watchCh, tenant, err := tx.FirstWatch(tableTenant, indexID, name)
	if err != nil {
		return 0, nil, fmt.Errorf("failed tenant lookup: %v", err)
	}

	existing, ok := tenant.(*pbtenant.Tenant)
	if tenant != nil && !ok {
		return 0, nil, fmt.Errorf("invalid type %T", tenant)
	}

	ws.Add(watchCh)
	if tenant == nil {
		// Return the tables index and watch it for changes if the tenant doesn't exist
		return maxIndexWatchTxn(tx, ws, tableTenant), nil, nil
	}

	return existing.ModifyIndex, existing, nil
}

func tenantListTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbtenant.Tenant, error) {
	iter, err := tx.Get(tableTenant, indexID)
	if err != nil {
		return 0, nil, fmt.Errorf("failed tenant lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the tenant table
	// This is sufficient to pick up any changes to tenants.
	idx := maxIndexWatchTxn(tx, ws, tableTenant)

	var result []*pbtenant.Tenant
	for entry := iter.Next(); entry != nil; entry = iter.Next() {
		tenant, _ := entry.(*pbtenant.Tenant)
		result = append(result, tenant)
	}

	return idx, result, nil
}

func tenantDeleteTxn(tx WriteTxn, idx uint64, name string) error {
	existing, err := tx.First(tableTenant, indexID, name)
	if err != nil {
		return fmt.Errorf("failed tenant lookup: %v", err)
	}

	if existing == nil {
		return nil
	}

	if existing.(*pbtenant.Tenant).IsActive() {
		return fmt.Errorf("Cannot delete a tenant without first marking for deletion")
	}

	if err := tx.Delete(tableTenant, existing); err != nil {
		return fmt.Errorf("failed deleting tenant: %v", err)
	}
	if err := tx.Insert("index", &IndexEntry{tableTenant, idx}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	return nil
}

func tenantListDeletedTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbtenant.Tenant, error) {
	iter, err := tx.Get(tableTenant, indexDeleted, true)
	if err != nil {
		return 0, nil, fmt.Errorf("failed tenant lookup: %v", err)
	}

	ws.Add(iter.WatchCh())

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the tenant table
	// This is sufficient to pick up any changes to tenant.
	idx := maxIndexTxn(tx, tableTenant)

	var result []*pbtenant.Tenant
	for t := iter.Next(); t != nil; t = iter.Next() {
		result = append(result, t.(*pbtenant.Tenant))
	}

	return idx, result, nil
}
