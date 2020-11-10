// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

type NamespaceExistenceError struct {
	Namespace          string
	DeletionInProgress bool
}

func (e *NamespaceExistenceError) Error() string {
	if e.DeletionInProgress {
		return fmt.Sprintf("Namespace %q is currently being delete", e.Namespace)
	}
	return fmt.Sprintf("Namespace %q does not exist", e.Namespace)
}

const (
	namespaceTableName          string = "namespace"
	namespaceDeletionsTableName string = "namespace-deletions"
)

func namespaceTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: namespaceTableName,
		Indexes: map[string]*memdb.IndexSchema{
			"id": {
				Name:         "id",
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
						if ns, ok := obj.(*pbnamespace.Namespace); ok {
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
			"id": {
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

func (r *Restore) Namespace(ns *pbnamespace.Namespace) error {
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

func (r *Restore) NamespaceDeletionStatus(status *pbnamespace.NamespaceDeletionStatus) error {
	if err := r.tx.Insert(namespaceDeletionsTableName, status); err != nil {
		return fmt.Errorf("failed restoring namespace: %v", err)
	}
	return nil
}

// NamespaceWrite will create or update a single Namespace within the store.
// This method is also used to mark a Namespace for deletion as that is really
// just an update to set the DeletedAt field.
func (s *Store) NamespaceWrite(idx uint64, ns *pbnamespace.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := namespaceWriteTxn(tx, idx, ns, allowMissingPolicyAndRoleIDs); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) NamespaceBatchWrite(idx uint64, namespaces []*pbnamespace.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	for _, ns := range namespaces {
		if err := namespaceWriteTxn(tx, idx, ns, allowMissingPolicyAndRoleIDs); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// NamespaceRead will retrieve a single Namespace from the state store.
func (s *Store) NamespaceRead(ws memdb.WatchSet, name string) (uint64, *pbnamespace.Namespace, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return namespaceReadTxn(tx, ws, name)
}

// NamespaceList will return a list of all Namespaces both active and deleted.
func (s *Store) NamespaceList(ws memdb.WatchSet) (uint64, []*pbnamespace.Namespace, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return namespaceListTxn(tx, ws)
}

// NamespaceDelete will remove a Namespace from memdb. This does not remove any linked
// data and should only be called after all the other data associated with a namespace
// has been removed. If other data exists, this will fail to delete the Namespace.
func (s *Store) NamespaceDelete(idx uint64, name string) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := namespaceDeleteTxn(tx, idx, name); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) NamespaceBatchDelete(idx uint64, names []string) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	for _, name := range names {
		if err := namespaceDeleteTxn(tx, idx, name); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) NamespaceListDeleted(ws memdb.WatchSet) (uint64, []*pbnamespace.Namespace, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return namespaceListDeletedTxn(tx, ws)
}

func (s *Store) NamespaceDeletionStatus(ws memdb.WatchSet, name string) (uint64, *pbnamespace.NamespaceDeletionStatus, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return namespaceDeletionStatusTxn(tx, ws, name)
}

func (s *Store) NamespaceDeletionStatusUpdate(idx uint64, name string, datacenter string, status *pbnamespace.NamespaceDatacenterDeletionStatus) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := namespaceDeletionStatusUpdateTxn(tx, idx, name, datacenter, status); err != nil {
		return err
	}

	return tx.Commit()
}

// namespaceWriteTxn is the inner method used to create or update a single Namespace in the store.
func namespaceWriteTxn(tx WriteTxn, idx uint64, ns *pbnamespace.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	existingRaw, err := tx.First(namespaceTableName, "id", ns.Name)
	if err != nil {
		return fmt.Errorf("failed namespace lookup: %v", err)
	}

	existing, _ := existingRaw.(*pbnamespace.Namespace)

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

	if err := resolveNamespaceACLLinks(tx, ns, allowMissingPolicyAndRoleIDs); err != nil {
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
		_, existingStatus, err := namespaceDeletionStatusTxn(tx, nil, ns.Name)
		if err != nil {
			return err
		}

		if existingStatus == nil {
			newStatus := &pbnamespace.NamespaceDeletionStatus{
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
func namespaceReadTxn(tx ReadTxn, ws memdb.WatchSet, name string) (uint64, *pbnamespace.Namespace, error) {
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

	fixed, err := fixupNamespaceACLLinks(tx, ns.(*pbnamespace.Namespace))
	if err != nil {
		return 0, nil, err
	}
	return fixed.ModifyIndex, fixed, nil
}

// namespaceListTxn is the inner method used to retrieve all the Namespaces from the store.
func namespaceListTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbnamespace.Namespace, error) {
	iter, err := tx.Get(namespaceTableName, "id")
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace table
	// This is sufficient to pick up any changes to namespaces.
	idx := maxIndexWatchTxn(tx, ws, namespaceTableName)

	var result []*pbnamespace.Namespace
	for ns := iter.Next(); ns != nil; ns = iter.Next() {
		final, err := fixupNamespaceACLLinks(tx, ns.(*pbnamespace.Namespace))
		if err != nil {
			return 0, nil, err
		}
		result = append(result, final)
	}

	return idx, result, nil
}

func namespaceListDeletedTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbnamespace.Namespace, error) {
	iter, err := tx.Get(namespaceTableName, "deleted", true)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	ws.Add(iter.WatchCh())

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace table
	// This is sufficient to pick up any changes to namespaces.
	idx := maxIndexTxn(tx, namespaceTableName)

	var result []*pbnamespace.Namespace
	for ns := iter.Next(); ns != nil; ns = iter.Next() {
		result = append(result, ns.(*pbnamespace.Namespace))
	}

	return idx, result, nil
}

func namespaceDeletionStatusTxn(tx ReadTxn, ws memdb.WatchSet, name string) (uint64, *pbnamespace.NamespaceDeletionStatus, error) {
	watchCh, raw, err := tx.FirstWatch(namespaceDeletionsTableName, "id", name)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace deletion lookup: %v", err)
	}

	ws.Add(watchCh)
	if raw == nil {
		return maxIndexWatchTxn(tx, ws, namespaceDeletionsTableName), nil, nil
	}

	status := raw.(*pbnamespace.NamespaceDeletionStatus)

	return status.ModifyIndex, status, nil
}

func namespaceDeletionStatusUpdateTxn(tx WriteTxn, idx uint64, name string, datacenter string, status *pbnamespace.NamespaceDatacenterDeletionStatus) error {
	_, existing, err := namespaceDeletionStatusTxn(tx, nil, name)
	if err != nil {
		return err
	}

	if existing == nil {
		return fmt.Errorf("Namespace %q is not currently being deleted", name)
	}

	newStatus := &pbnamespace.NamespaceDeletionStatus{
		Name:        existing.Name,
		DeletedAt:   existing.DeletedAt,
		CreateIndex: existing.CreateIndex,
		ModifyIndex: idx,
		Statuses:    make(map[string]*pbnamespace.NamespaceDatacenterDeletionStatus),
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

// namespaceDeleteTxn is the inner method used to delete a namespace. This should only be called
// after all the data associated with the Namespace has been deleted.
func namespaceDeleteTxn(tx WriteTxn, idx uint64, name string) error {
	existing, err := tx.First(namespaceTableName, "id", name)
	if err != nil {
		return fmt.Errorf("failed namespace lookup: %v", err)
	}

	if existing == nil {
		return nil
	}

	if err := allowNamespaceDelete(existing.(*pbnamespace.Namespace)); err != nil {
		return err
	}

	if err := tx.Delete(namespaceTableName, existing); err != nil {
		return fmt.Errorf("failed deleting namespace: %v", err)
	}
	if err := tx.Insert("index", &IndexEntry{namespaceTableName, idx}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	// remove any deletion statuses
	_, status, err := namespaceDeletionStatusTxn(tx, nil, name)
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

func validateNamespaceExistence(tx ReadTxn, name string, restore bool) error {
	if name == pbnamespace.DefaultName {
		return nil
	}

	// During snapshot restores we don't validate namespaces as they already have been validated
	// Not only is the double validation undesirable it can cause problems. In particular
	// if a snapshot was made after a namespace was marked for deletion but prior to it actually
	// being removed along with any data it contains, then previously we would have failed to
	// load that snapshot during a restore as the data validation for the namespace of the
	// resources would error. One approach could have been to just catch this error and
	// ignore the insertion during a restore. However that could potentially leave the state of
	// data on different servers in an inconsistent state.
	if restore {
		return nil
	}

	_, ns, err := namespaceReadTxn(tx, nil, name)
	if err != nil {
		return err
	}

	if ns == nil || (ns.DeletedAt != nil && !ns.DeletedAt.IsZero()) {
		return &NamespaceExistenceError{Namespace: name, DeletionInProgress: ns != nil}
	}

	return nil
}

func allowNamespaceDelete(ns *pbnamespace.Namespace) error {
	if ns.DeletedAt == nil || ns.DeletedAt.IsZero() {
		return fmt.Errorf("Cannot delete a namespace without first marking for deletion")
	}

	return nil
}

func resolveNamespaceACLLinks(tx ReadTxn, ns *pbnamespace.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	if ns.ACLs != nil {
		_, err := resolveACLLinks(tx, ns.ACLs.PolicyDefaults, func(tx ReadTxn, policyID string) (string, error) {
			policy, err := getPolicyWithTxn(tx, nil, policyID, aclPolicyGetByID, nil)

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

		_, err = resolveACLLinks(tx, ns.ACLs.RoleDefaults, func(tx ReadTxn, roleID string) (string, error) {
			role, err := getRoleWithTxn(tx, nil, roleID, aclRoleGetByID, structs.DefaultEnterpriseMeta())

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

func fixupNamespaceACLLinks(tx ReadTxn, ns *pbnamespace.Namespace) (*pbnamespace.Namespace, error) {
	if ns.ACLs == nil {
		return ns, nil
	}

	fixedPolicies, policiesModified, err := fixupACLLinks(tx, ns.ACLs.PolicyDefaults, func(tx ReadTxn, policyID string) (string, error) {
		policy, err := getPolicyWithTxn(tx, nil, policyID, aclPolicyGetByID, nil)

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

	fixedRoles, rolesModified, err := fixupACLLinks(tx, ns.ACLs.RoleDefaults, func(tx ReadTxn, roleID string) (string, error) {
		role, err := getRoleWithTxn(tx, nil, roleID, aclRoleGetByID, structs.DefaultEnterpriseMeta())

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
	clone.ACLs = &pbnamespace.NamespaceACLConfig{
		PolicyDefaults: fixedPolicies,
		RoleDefaults:   fixedRoles,
	}

	return &clone, nil
}
