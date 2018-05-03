package state

import (
   "fmt"

   "github.com/hashicorp/go-memdb"
   "github.com/hashicorp/consul/agent/consul/license"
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
func (s *Snapshot) License() (*license.SignedLicense, error) {
   c, err := s.tx.First("license", "id")
   if err != nil {
      return nil, err
   }

   signed, ok := c.(*license.SignedLicense)
   if !ok {
      return nil, nil
   }

   return signed, nil
}

// License is used when restoring from a snapshot.
func (s *Restore) License(signed *license.SignedLicense) error {
   if err := s.tx.Insert("license", signed); err != nil {
      return fmt.Errorf("failed restoring license: %s", err)
   }
   
   return nil
}

// License is used to get the current License Blob.
func (s *Store) License() (uint64, *license.SignedLicense, error) {
   tx := s.db.Txn(false)
   defer tx.Abort()

   // Get the license blob
   c, err := tx.First("license", "id")
   if err != nil {
      return 0, nil, fmt.Errorf("failed license lookup: %s", err)
   }

   signed, ok := c.(*license.SignedLicense)
   if !ok {
      return 0, nil, nil
   }

   return signed.ModifyIndex, signed, nil
}

// LicenseSet is used to set the current License Blob.
func (s *Store) LicenseSet(idx uint64, signed *license.SignedLicense) error {
   tx := s.db.Txn(true)
   defer tx.Abort()

   
   s.licenseSetTxn(idx, tx, signed)

   tx.Commit()
   return nil
}

// LicenseCAS is used to try updating the License with a given Raft index. If the CAS
// index specified is not equal to the last observed index for the license, then the
// call is a noop
func (s *Store) LicenseCAS(idx, cidx uint64, signed *license.SignedLicense) (bool, error) {
   tx := s.db.Txn(true)
   defer tx.Abort()

   // Check for an existing config
   existing, err := tx.First("license", "id")
   if err != nil {
      return false, fmt.Errorf("failed license lookup: %s", err)
   }

   // If the existing index does not match the provided CAS
   // index arg, then we shouldn't update anything and can safely
   // return early here.
   e, ok := existing.(*license.SignedLicense)
   if !ok || e.ModifyIndex != cidx {
      return false, nil
   }

   s.licenseSetTxn(idx, tx, signed)

   tx.Commit()
   return true, nil
}

func (s *Store) licenseSetTxn(idx uint64, tx *memdb.Txn, signed *license.SignedLicense) error {
   // Check for an existing license
   existing, err := tx.First("license", "id")
   if err != nil {
      return fmt.Errorf("failed license lookup: %s", err)
   }

   // Set the indexes.
   if existing != nil {
      signed.CreateIndex = existing.(*license.SignedLicense).CreateIndex
   } else {
      signed.CreateIndex = idx
   }
   signed.ModifyIndex = idx

   if err := tx.Insert("license", signed); err != nil {
      return fmt.Errorf("failed updating license: %s", err)
   }
   return nil
}
