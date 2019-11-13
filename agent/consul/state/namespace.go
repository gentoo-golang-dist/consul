// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
)

const (
	namespaceTableName          string = "namespace"
	namespaceDeletionsTableName string = "namespace-deletions"
)

func namespaceTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: namespaceTableName,
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Name",
					Lowercase: true,
				},
			},
			"deleted": &memdb.IndexSchema{
				Name:         "deleted",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.ConditionalIndex{
					Conditional: func(obj interface{}) (bool, error) {
						if ns, ok := obj.(*agentpb.Namespace); ok {
							return !ns.IsActive(), nil
						}
						return false, nil
					},
				},
			},
		},
	}
}

func namespaceDeletionsTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: namespaceDeletionsTableName,
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Name",
					Lowercase: true,
				},
			},
		},
	}
}

func init() {
	registerSchema(namespaceTableSchema)
	registerSchema(namespaceDeletionsTableSchema)
}

func (s *Snapshot) Namespaces() (memdb.ResultIterator, error) {
	iter, err := s.tx.Get(namespaceTableName, "id")
	if err != nil {
		return nil, err
	}
	return iter, nil
}

func (r *Restore) Namespace(ns *agentpb.Namespace) error {
	if err := r.tx.Insert(namespaceTableName, ns); err != nil {
		return fmt.Errorf("failed restoring namespace: %v", err)
	}

	return nil
}

func (s *Snapshot) NamespaceDeletionStatuses() (memdb.ResultIterator, error) {
	iter, err := s.tx.Get(namespaceDeletionsTableName, "id")
	if err != nil {
		return nil, err
	}
	return iter, nil
}

func (r *Restore) NamespaceDeletionStatus(status *agentpb.NamespaceDeletionStatus) error {
	if err := r.tx.Insert(namespaceDeletionsTableName, status); err != nil {
		return fmt.Errorf("failed restoring namespace: %v", err)
	}
	return nil
}

// NamespaceWrite will create or update a single Namespace within the store.
// This method is also used to mark a Namespace for deletion as that is really
// just an update to set the DeletedAt field.
func (s *Store) NamespaceWrite(idx uint64, ns *agentpb.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	tx := s.db.Txn(true)
	defer tx.Abort()

	if err := s.namespaceWriteTxn(tx, idx, ns, allowMissingPolicyAndRoleIDs); err != nil {
		return err
	}

	tx.Commit()
	return nil
}

func (s *Store) NamespaceBatchWrite(idx uint64, namespaces []*agentpb.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	tx := s.db.Txn(true)
	defer tx.Abort()

	for _, ns := range namespaces {
		if err := s.namespaceWriteTxn(tx, idx, ns, allowMissingPolicyAndRoleIDs); err != nil {
			return err
		}
	}

	tx.Commit()
	return nil
}

// NamespaceRead will retrieve a single Namespace from the state store.
func (s *Store) NamespaceRead(ws memdb.WatchSet, name string) (uint64, *agentpb.Namespace, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.namespaceReadTxn(tx, ws, name)
}

// NamespaceList will return a list of all Namespaces both active and deleted.
func (s *Store) NamespaceList(ws memdb.WatchSet) (uint64, []*agentpb.Namespace, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.namespaceListTxn(tx, ws)
}

// NamespaceDelete will remove a Namespace from memdb. This does not remove any linked
// data and should only be called after all the other data associated with a namespace
// has been removed. If other data exists, this will fail to delete the Namespace.
func (s *Store) NamespaceDelete(idx uint64, name string) error {
	tx := s.db.Txn(true)
	defer tx.Abort()

	if err := s.namespaceDeleteTxn(tx, idx, name); err != nil {
		return err
	}

	tx.Commit()
	return nil
}

func (s *Store) NamespaceBatchDelete(idx uint64, names []string) error {
	tx := s.db.Txn(true)
	defer tx.Abort()

	for _, name := range names {
		if err := s.namespaceDeleteTxn(tx, idx, name); err != nil {
			return err
		}
	}

	tx.Commit()
	return nil
}

func (s *Store) NamespaceListDeleted(ws memdb.WatchSet) (uint64, []*agentpb.Namespace, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.namespaceListDeletedTxn(tx, ws)
}

func (s *Store) NamespaceDeletionStatus(ws memdb.WatchSet, name string) (uint64, *agentpb.NamespaceDeletionStatus, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.namespaceDeletionStatusTxn(tx, ws, name)
}

func (s *Store) NamespaceDeletionStatusUpdate(idx uint64, name string, datacenter string, status *agentpb.NamespaceDatacenterDeletionStatus) error {
	tx := s.db.Txn(true)
	defer tx.Abort()

	if err := s.namespaceDeletionStatusUpdateTxn(tx, idx, name, datacenter, status); err != nil {
		return err
	}

	tx.Commit()
	return nil
}

// namespaceWriteTxn is the inner method used to create or update a single Namespace in the store.
func (s *Store) namespaceWriteTxn(tx *memdb.Txn, idx uint64, ns *agentpb.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	existingRaw, err := tx.First(namespaceTableName, "id", ns.Name)
	if err != nil {
		return fmt.Errorf("failed namespace lookup: %v", err)
	}

	existing, _ := existingRaw.(*agentpb.Namespace)

	if existing != nil {
		// prevent modifications to a Namespace marked for deletion
		if existing.DeletedAt != nil && !existing.DeletedAt.IsZero() {
			return fmt.Errorf("cannot write to namespace %q that is marked for deletion", existing.Name)
		}

		ns.CreateIndex = existing.CreateIndex
	} else {
		// cannot create a policy while simultaneously marking for deletion
		if ns.DeletedAt != nil && !ns.DeletedAt.IsZero() {
			return fmt.Errorf("Cannot create namespace that is marked for deletion")
		}

		ns.CreateIndex = idx
	}

	ns.ModifyIndex = idx

	// TODO (namespaces) - maybe detect that the namespace hasn't changed and ignore the write

	if err := s.resolveNamespaceACLLinks(tx, ns, allowMissingPolicyAndRoleIDs); err != nil {
		return fmt.Errorf("failed validating namespace: %v", err)
	}

	if err := tx.Insert(namespaceTableName, ns); err != nil {
		return fmt.Errorf("failed inserting namespace: %v", err)
	}
	if err := tx.Insert("index", &IndexEntry{namespaceTableName, ns.ModifyIndex}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	if !ns.IsActive() {
		// ensure we are tracking deletion progress
		_, existingStatus, err := s.namespaceDeletionStatusTxn(tx, nil, ns.Name)
		if err != nil {
			return err
		}

		if existingStatus == nil {
			newStatus := &agentpb.NamespaceDeletionStatus{
				Name:        ns.Name,
				DeletedAt:   ns.DeletedAt,
				CreateIndex: idx,
				ModifyIndex: idx,
				Statuses:    nil,
			}

			if err := tx.Insert(namespaceDeletionsTableName, newStatus); err != nil {
				return fmt.Errorf("failed inserting namespace deletion status: %v", err)
			}

			if err := tx.Insert("index", &IndexEntry{namespaceDeletionsTableName, newStatus.ModifyIndex}); err != nil {
				return fmt.Errorf("failed updating index: %v", err)
			}
		}
	}

	return nil
}

// namespaceReadTxn is the inner method used to retrieve a single Namespace from the store.
func (s *Store) namespaceReadTxn(tx *memdb.Txn, ws memdb.WatchSet, name string) (uint64, *agentpb.Namespace, error) {
	// Retrieve the namespace.
	watchCh, ns, err := tx.FirstWatch(namespaceTableName, "id", name)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	ws.Add(watchCh)
	if ns == nil {
		// Return the tables index and watch it for changes if the namespace doesn't exist
		return maxIndexWatchTxn(tx, ws, namespaceTableName), nil, nil
	}

	fixed, err := s.fixupNamespaceACLLinks(tx, ns.(*agentpb.Namespace))
	if err != nil {
		return 0, nil, err
	}
	return fixed.ModifyIndex, fixed, nil
}

// namespaceListTxn is the inner method used to retrieve all the Namespaces from the store.
func (s *Store) namespaceListTxn(tx *memdb.Txn, ws memdb.WatchSet) (uint64, []*agentpb.Namespace, error) {
	iter, err := tx.Get(namespaceTableName, "id")
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace table
	// This is sufficient to pick up any changes to namespaces.
	idx := maxIndexWatchTxn(tx, ws, namespaceTableName)

	var result []*agentpb.Namespace
	for ns := iter.Next(); ns != nil; ns = iter.Next() {
		final, err := s.fixupNamespaceACLLinks(tx, ns.(*agentpb.Namespace))
		if err != nil {
			return 0, nil, err
		}
		result = append(result, final)
	}

	return idx, result, nil
}

func (s *Store) namespaceListDeletedTxn(tx *memdb.Txn, ws memdb.WatchSet) (uint64, []*agentpb.Namespace, error) {
	iter, err := tx.Get(namespaceTableName, "deleted", true)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	ws.Add(iter.WatchCh())

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace table
	// This is sufficient to pick up any changes to namespaces.
	idx := maxIndexTxn(tx, namespaceTableName)

	var result []*agentpb.Namespace
	for ns := iter.Next(); ns != nil; ns = iter.Next() {
		result = append(result, ns.(*agentpb.Namespace))
	}

	return idx, result, nil
}

func (s *Store) namespaceDeletionStatusTxn(tx *memdb.Txn, ws memdb.WatchSet, name string) (uint64, *agentpb.NamespaceDeletionStatus, error) {
	watchCh, raw, err := tx.FirstWatch(namespaceDeletionsTableName, "id", name)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace deletion lookup: %v", err)
	}

	ws.Add(watchCh)
	if raw == nil {
		return maxIndexWatchTxn(tx, ws, namespaceDeletionsTableName), nil, nil
	}

	status := raw.(*agentpb.NamespaceDeletionStatus)

	return status.ModifyIndex, status, nil
}

func (s *Store) namespaceDeletionStatusUpdateTxn(tx *memdb.Txn, idx uint64, name string, datacenter string, status *agentpb.NamespaceDatacenterDeletionStatus) error {
	_, existing, err := s.namespaceDeletionStatusTxn(tx, nil, name)
	if err != nil {
		return err
	}

	if existing == nil {
		return fmt.Errorf("Namespace %q is not currently being deleted", name)
	}

	newStatus := &agentpb.NamespaceDeletionStatus{
		Name:        existing.Name,
		DeletedAt:   existing.DeletedAt,
		CreateIndex: existing.CreateIndex,
		ModifyIndex: idx,
		Statuses:    make(map[string]*agentpb.NamespaceDatacenterDeletionStatus),
	}

	for dc, dcStatus := range existing.Statuses {
		newStatus.Statuses[dc] = dcStatus
	}
	newStatus.Statuses[datacenter] = status

	if err := tx.Insert(namespaceDeletionsTableName, newStatus); err != nil {
		return fmt.Errorf("failed inserting namespace deletion status: %v", err)
	}

	if err := tx.Insert("index", &IndexEntry{namespaceDeletionsTableName, newStatus.ModifyIndex}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	return nil
}

func (s *Store) namespaceDeletionStatusListTxn(tx *memdb.Txn, ws memdb.WatchSet) (uint64, []*agentpb.NamespaceDeletionStatus, error) {
	iter, err := tx.Get(namespaceDeletionsTableName, "id")
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace deletion status listing: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace table
	// This is sufficient to pick up any changes to namespace deletion statuses
	idx := maxIndexWatchTxn(tx, ws, namespaceDeletionsTableName)

	var result []*agentpb.NamespaceDeletionStatus
	for status := iter.Next(); status != nil; status = iter.Next() {
		result = append(result, status.(*agentpb.NamespaceDeletionStatus))
	}

	return idx, result, nil
}

// namespaceDeleteTxn is the inner method used to delete a namespace. This should only be called
// after all the data associated with the Namespace has been deleted.
func (s *Store) namespaceDeleteTxn(tx *memdb.Txn, idx uint64, name string) error {
	existing, err := tx.First(namespaceTableName, "id", name)
	if err != nil {
		return fmt.Errorf("failed namespace lookup: %v", err)
	}

	if existing == nil {
		return nil
	}

	if err := s.allowNamespaceDelete(existing.(*agentpb.Namespace)); err != nil {
		return err
	}

	if err := tx.Delete(namespaceTableName, existing); err != nil {
		return fmt.Errorf("failed deleting namespace: %v", err)
	}
	if err := tx.Insert("index", &IndexEntry{namespaceTableName, idx}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	// remove any deletion statuses
	_, status, err := s.namespaceDeletionStatusTxn(tx, nil, name)
	if err != nil {
		return fmt.Errorf("failed looking up deletion status for namespace %s: %v", name, err)
	}

	if status != nil {
		if err := tx.Delete(namespaceDeletionsTableName, status); err != nil {
			return fmt.Errorf("failed removing namespace deletion status: %v", err)
		}

		if err := tx.Insert("index", &IndexEntry{namespaceDeletionsTableName, idx}); err != nil {
			return fmt.Errorf("failed updating index: %v", err)
		}
	}

	return nil
}

func (s *Store) validateNamespaceExistence(tx *memdb.Txn, name string) error {
	if name == agentpb.NamespaceDefaultName {
		return nil
	}

	_, ns, err := s.namespaceReadTxn(tx, nil, name)
	if err != nil {
		return err
	}

	if ns == nil {
		return fmt.Errorf("Namespace %q does not exist", name)
	} else if ns.DeletedAt != nil && !ns.DeletedAt.IsZero() {
		return fmt.Errorf("Namespace %q is currently being deleted", name)
	}

	return nil
}

func (s *Store) allowNamespaceDelete(ns *agentpb.Namespace) error {
	// TODO (namespaces) add checks to ensure we don't actually delete a
	// namespace that has data associated with it. When we do this ensure
	// that we have tests for this function

	if ns.DeletedAt == nil || ns.DeletedAt.IsZero() {
		return fmt.Errorf("Cannot delete a namespace without first marking for deletion")
	}

	return nil
}

func (s *Store) resolveNamespaceACLLinks(tx *memdb.Txn, ns *agentpb.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	if ns.ACLs != nil {
		_, err := s.resolveACLLinks(tx, ns.ACLs.PolicyDefaults, func(tx *memdb.Txn, policyID string) (string, error) {
			policy, err := s.getPolicyWithTxn(tx, nil, policyID, s.aclPolicyGetByID, nil)

			if err != nil {
				return "", err
			}

			if policy != nil {
				return policy.Name, nil
			}

			if allowMissingPolicyAndRoleIDs {
				return "", nil
			}

			return "", fmt.Errorf("No such policy with ID: %s", policyID)
		})
		if err != nil {
			return err
		}

		_, err = s.resolveACLLinks(tx, ns.ACLs.RoleDefaults, func(tx *memdb.Txn, roleID string) (string, error) {
			role, err := s.getRoleWithTxn(tx, nil, roleID, s.aclRoleGetByID, structs.DefaultEnterpriseMeta())

			if err != nil {
				return "", err
			}

			if role != nil {
				return role.Name, nil
			}

			if allowMissingPolicyAndRoleIDs {
				return "", nil
			}

			return "", fmt.Errorf("No such role with ID: %s", roleID)
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) fixupNamespaceACLLinks(tx *memdb.Txn, ns *agentpb.Namespace) (*agentpb.Namespace, error) {
	if ns.ACLs == nil {
		return ns, nil
	}

	fixedPolicies, policiesModified, err := s.fixupACLLinks(tx, ns.ACLs.PolicyDefaults, func(tx *memdb.Txn, policyID string) (string, error) {
		policy, err := s.getPolicyWithTxn(tx, nil, policyID, s.aclPolicyGetByID, nil)

		if err != nil {
			return "", err
		}

		if policy != nil {
			return policy.Name, nil
		}

		return "", nil
	})
	if err != nil {
		return nil, err
	}

	fixedRoles, rolesModified, err := s.fixupACLLinks(tx, ns.ACLs.RoleDefaults, func(tx *memdb.Txn, roleID string) (string, error) {
		role, err := s.getRoleWithTxn(tx, nil, roleID, s.aclRoleGetByID, structs.DefaultEnterpriseMeta())

		if err != nil {
			return "", err
		}

		if role != nil {
			return role.Name, nil
		}

		return "", nil
	})
	if err != nil {
		return nil, err
	}

	if !policiesModified && !rolesModified {
		return ns, nil
	}

	clone := *ns
	clone.ACLs = &agentpb.NamespaceACLConfig{
		PolicyDefaults: fixedPolicies,
		RoleDefaults:   fixedRoles,
	}

	return &clone, nil
}
