// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-memdb"
)

func licenseTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "license",
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: true,
				Unique:       true,
				Indexer: &memdb.ConditionalIndex{
					Conditional: func(obj interface{}) (bool, error) { return true, nil },
				},
			},
		},
	}
}

func init() {
	registerSchema(licenseTableSchema)
}

// License is used to pull the license blob from the snapshot
func (s *Snapshot) License() (*structs.StoredLicense, error) {
	c, err := s.tx.First("license", "id")
	if err != nil {
		return nil, err
	}

	lic, ok := c.(*structs.StoredLicense)
	if !ok {
		return nil, nil
	}

	return lic, nil
}

// License is used when restoring from a snapshot.
func (s *Restore) License(lic *structs.StoredLicense) error {
	if err := s.tx.Insert("license", lic); err != nil {
		return fmt.Errorf("failed restoring license: %s", err)
	}

	return nil
}

// License is used to get the current License Blob.
func (s *Store) License(ws memdb.WatchSet) (uint64, *structs.StoredLicense, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	// Get the license blob
	watchCh, c, err := tx.FirstWatch("license", "id")
	if err != nil {
		return 0, nil, fmt.Errorf("failed license lookup: %s", err)
	}
	ws.Add(watchCh)

	lic, ok := c.(*structs.StoredLicense)
	if !ok {
		return 0, nil, nil
	}

	return lic.ModifyIndex, lic, nil
}

// LicenseSet is used to set the current License Blob.
func (s *Store) LicenseSet(idx uint64, lic *structs.StoredLicense) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := s.licenseSetTxn(idx, tx, lic); err != nil {
		return err
	}

	return tx.Commit()
}

// LicenseCAS performs a check-and-set operation to update the stored license
func (s *Store) LicenseCAS(idx, cidx uint64, lic *structs.StoredLicense) (bool, error) {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	// Check for an existing license
	existing, err := tx.First("license", "id")
	if err != nil {
		return false, fmt.Errorf("failed license lookup: %s", err)
	}

	// If the existing index does not match the provided CAS
	// index arg, then we shouldn't update anything and can safely
	// return early here.
	e, ok := existing.(*structs.StoredLicense)
	if !ok || e.ModifyIndex != cidx {
		return false, nil
	}

	if err := s.licenseSetTxn(idx, tx, lic); err != nil {
		return false, err
	}

	err = tx.Commit()
	return err == nil, err
}

func (s *Store) licenseSetTxn(idx uint64, tx *txn, lic *structs.StoredLicense) error {
	// Check for an existing license
	existing, err := tx.First("license", "id")
	if err != nil {
		return fmt.Errorf("failed license lookup: %s", err)
	}

	// Set the indexes.
	if existing != nil {
		lic.CreateIndex = existing.(*structs.StoredLicense).CreateIndex
	} else {
		lic.CreateIndex = idx
	}
	lic.ModifyIndex = idx

	if err := tx.Insert("license", lic); err != nil {
		return fmt.Errorf("failed updating license: %s", err)
	}
	return nil
}

// LicenseDelete removes the license from the state store
func (s *Store) LicenseDelete(cidx uint64) (bool, error) {
	tx := s.db.WriteTxn(cidx)
	defer tx.Abort()

	existing, err := tx.First("license", "id")
	if err != nil {
		return false, fmt.Errorf("failed license lookup: %v", err)
	}

	// Only remove the license if one exists and is at the right index.
	if existing == nil || (cidx > 0 && existing.(*structs.StoredLicense).ModifyIndex != cidx) {
		return false, nil
	}

	if err := tx.Delete("license", existing); err != nil {
		return false, fmt.Errorf("failed to delete the license: %v", err)
	}

	err = tx.Commit()
	return err == nil, err
}
