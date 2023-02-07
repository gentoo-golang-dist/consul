//go:build consulent
// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
)

// areasTableSchema returns a new table schema used for storing areas.
func areasTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "areas",
		Indexes: map[string]*memdb.IndexSchema{
			"id": {
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer:      newAreaIndex(),
			},
			"datacenter": {
				Name:         "datacenter",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.StringFieldIndex{
					Field:     "PeerDatacenter",
					Lowercase: true,
				},
			},
		},
	}
}

// areaIndex wraps a UUID indexer to make it compatible with our strong
// types.AreaID.
type areaIndex struct {
	uuidIndex *memdb.UUIDFieldIndex
}

// newAreaIndex returns a new UUID indexer for types.AreaID.
func newAreaIndex() *areaIndex {
	return &areaIndex{
		uuidIndex: &memdb.UUIDFieldIndex{
			Field: "ID",
		},
	}
}

// See memdb.SingleIndexer.
func (a *areaIndex) FromObject(obj interface{}) (bool, []byte, error) {
	area, ok := obj.(*structs.Area)
	if !ok {
		return false, nil, fmt.Errorf("field 'ID' for %#v is invalid", obj)
	}

	surrogate := struct{ ID string }{string(area.ID)}
	return a.uuidIndex.FromObject(surrogate)
}

// See memdb.Indexer.
func (a *areaIndex) FromArgs(args ...interface{}) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("must provide only a single argument")
	}

	areaID, ok := args[0].(types.AreaID)
	if !ok {
		return nil, fmt.Errorf("argument must be a types.AreaID")
	}

	return a.uuidIndex.FromArgs(string(areaID))
}

// See memdb.PrefixIndexer.
func (a *areaIndex) PrefixFromArgs(args ...interface{}) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("must provide only a single argument")
	}

	areaID, ok := args[0].(types.AreaID)
	if !ok {
		return nil, fmt.Errorf("argument must be a types.AreaID")
	}

	return a.uuidIndex.PrefixFromArgs(string(areaID))
}

// Areas is used to pull all the Areas from the snapshot.
func (s *Snapshot) Areas() (memdb.ResultIterator, error) {
	iter, err := s.tx.Get("areas", "id")
	if err != nil {
		return nil, err
	}
	return iter, nil
}

// Area is used when restoring from a snapshot. For general inserts, use AreaSet.
func (s *Restore) Area(area *structs.Area) error {
	if err := s.tx.Insert("areas", area); err != nil {
		return fmt.Errorf("failed restoring area: %s", err)
	}

	if err := indexUpdateMaxTxn(s.tx, area.ModifyIndex, "areas"); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

// AreaSet is used to insert an area into the state store.
func (s *Store) AreaSet(idx uint64, area *structs.Area) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := areaCreateTxn(tx, idx, area); err != nil {
		return err
	}

	return tx.Commit()
}

// areaCreateTxn is the inner method used to create an area with the proper indexes
// in the state store.
func areaCreateTxn(tx WriteTxn, idx uint64, area *structs.Area) error {
	if area.ID == "" {
		return fmt.Errorf("missing area ID")
	}

	if canWrite, err := canJoinDatacenters(tx, nil); err != nil {
		return err
	} else if !canWrite {
		return fmt.Errorf("network areas cannot be manipulated while multiple admin partitions exist")
	}

	// Check for an existing area (we don't allow updates).
	existing, err := tx.First("areas", "id", area.ID)
	if err != nil {
		return fmt.Errorf("failed area lookup: %s", err)
	}
	if existing != nil {
		return fmt.Errorf("area %q already exists", area.ID)
	}

	// Also make sure we don't have an existing area with this peer
	// datacenter; there can only be one.
	existing, err = tx.First("areas", "datacenter", area.PeerDatacenter)
	if err != nil {
		return fmt.Errorf("failed area lookup: %s", err)
	}
	if existing != nil {
		existingID := existing.(*structs.Area).ID
		return fmt.Errorf("area %q with peer datacenter %q already exists",
			existingID, area.PeerDatacenter)
	}

	// Set the indexes.
	area.CreateIndex = idx
	area.ModifyIndex = idx

	// Insert the area.
	if err := tx.Insert("areas", area); err != nil {
		return fmt.Errorf("failed inserting area: %s", err)
	}
	if err := tx.Insert(tableIndex, &IndexEntry{"areas", idx}); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

// AreaUpdate is used to update an existing area in the state store.
func (s *Store) AreaUpdate(idx uint64, area *structs.Area) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := areaUpdateTxn(tx, idx, area); err != nil {
		return err
	}

	return tx.Commit()
}

// areaUpdateTxn is the inner method used to update an area with the proper indexes
// in the state store.
func areaUpdateTxn(tx WriteTxn, idx uint64, area *structs.Area) error {
	if area.ID == "" {
		return fmt.Errorf("missing area ID")
	}

	if canWrite, err := canJoinDatacenters(tx, nil); err != nil {
		return err
	} else if !canWrite {
		return fmt.Errorf("network areas cannot be manipulated while multiple admin partitions exist")
	}

	// Make sure there's existing area (we don't allow creates).
	existing, err := tx.First("areas", "id", area.ID)
	if err != nil {
		return fmt.Errorf("failed area lookup: %s", err)
	}
	if existing == nil {
		return fmt.Errorf("area %q does not exist", area.ID)
	}

	// Set the indexes.
	area.ModifyIndex = idx

	// Update the area.
	if err := tx.Insert("areas", area); err != nil {
		return fmt.Errorf("failed updating area: %s", err)
	}
	if err := tx.Insert(tableIndex, &IndexEntry{"areas", idx}); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

// AreaGet is used to look up an existing area by ID.
func (s *Store) AreaGet(ws memdb.WatchSet, areaID types.AreaID) (uint64, *structs.Area, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	// Get the table index.
	idx := maxIndexTxn(tx, "areas")

	// Query for the existing area.
	watchCh, area, err := tx.FirstWatch("areas", "id", areaID)
	if err != nil {
		return 0, nil, fmt.Errorf("failed area lookup: %s", err)
	}
	ws.Add(watchCh)

	if area != nil {
		return idx, area.(*structs.Area), nil
	}
	return idx, nil, nil
}

// AreaList is used to list out all of the areas in the state store.
func (s *Store) AreaList(ws memdb.WatchSet) (uint64, structs.Areas, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	// Get the table index.
	idx := maxIndexTxn(tx, "areas")

	// Return the Areas.
	areas, err := areaListTxn(tx, ws)
	if err != nil {
		return 0, nil, fmt.Errorf("failed area lookup: %s", err)
	}
	return idx, areas, nil
}

// areaListTxn is used to list out all of the areas in the state store.
func areaListTxn(tx ReadTxn, ws memdb.WatchSet) (structs.Areas, error) {
	// Query all of the areas in the state store.
	iter, err := tx.Get("areas", "id")
	if err != nil {
		return nil, fmt.Errorf("failed area lookup: %s", err)
	}
	ws.Add(iter.WatchCh())

	// Go over all of the areas and build the response.
	var result structs.Areas
	for area := iter.Next(); area != nil; area = iter.Next() {
		a := area.(*structs.Area)
		result = append(result, a)
	}
	return result, nil
}

func hasNetworkAreas(tx ReadTxn, ws memdb.WatchSet) (bool, error) {
	watchCh, first, err := tx.FirstWatch("areas", "id")
	if err != nil {
		return false, fmt.Errorf("failed area lookup: %s", err)
	}
	ws.Add(watchCh)

	return first != nil, nil
}

// AreaDelete is used to remove an existing areas from the state store. If
// the area does not exist this is a no-op and no error is returned.
func (s *Store) AreaDelete(idx uint64, areaID types.AreaID) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := areaDeleteTxn(tx, idx, areaID); err != nil {
		return err
	}

	return tx.Commit()
}

// areaDeleteTxn is used to delete an area from the state store within
// an existing transaction.
func areaDeleteTxn(tx WriteTxn, idx uint64, areaID types.AreaID) error {
	// Look up the existing area.
	area, err := tx.First("areas", "id", areaID)
	if err != nil {
		return fmt.Errorf("failed area lookup: %s", err)
	}
	if area == nil {
		return nil
	}

	// Delete the area from the state store and update indexes.
	if err := tx.Delete("areas", area); err != nil {
		return fmt.Errorf("failed deleting area: %s", err)
	}
	if err := tx.Insert(tableIndex, &IndexEntry{"areas", idx}); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}
