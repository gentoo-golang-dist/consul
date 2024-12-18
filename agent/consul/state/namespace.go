//go:build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/go-memdb"
	"google.golang.org/protobuf/proto"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

type NamespaceExistenceError struct {
	Namespace          string
	Partition          string
	DeletionInProgress bool
}

func (e *NamespaceExistenceError) Error() string {
	if e.DeletionInProgress {
		return fmt.Sprintf("Namespace %q is currently being deleted in Partition %q", e.Namespace, e.Partition)
	}
	return fmt.Sprintf("Namespace %q does not exist in Partition %q", e.Namespace, e.Partition)
}

type PartitionExistenceError struct {
	Partition          string
	DeletionInProgress bool
}

func (t *PartitionExistenceError) Error() string {
	if t.DeletionInProgress {
		return fmt.Sprintf("Partition %q is currently being deleted", t.Partition)
	}
	return fmt.Sprintf("Partition %q does not exist", t.Partition)
}

const (
	tableNamespace          = "namespace"
	tableNamespaceDeletions = "namespace-deletions"
)

func namespaceTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: tableNamespace,
		Indexes: map[string]*memdb.IndexSchema{
			indexID: {
				Name:         indexID,
				AllowMissing: false,
				Unique:       true,
				Indexer: indexerSingleWithPrefix[Query, *pbnamespace.Namespace, string]{
					readIndex:   indexNamespaceFromQuery,
					writeIndex:  indexFromNamespace,
					prefixIndex: indexFromString,
				},
			},
			indexDeleted: {
				Name:         indexDeleted,
				AllowMissing: false,
				Unique:       false,
				Indexer: indexerSingle[BoolQuery, *pbnamespace.Namespace]{
					readIndex:  indexDeletedFromBoolQuery,
					writeIndex: indexDeletedFromNamespace,
				},
			},
		},
	}
}

func indexNamespaceFromQuery(q Query) ([]byte, error) {
	var b indexBuilder
	b.String(q.PartitionOrDefault())
	b.String(strings.ToLower(q.Value))
	return b.Bytes(), nil
}

func indexFromNamespace(ns *pbnamespace.Namespace) ([]byte, error) {
	var b indexBuilder
	b.String(ns.PartitionOrDefault())
	b.String(strings.ToLower(ns.Name))
	return b.Bytes(), nil
}

func indexDeletedFromNamespace(ns *pbnamespace.Namespace) ([]byte, error) {
	var b indexBuilder
	b.Raw([]byte{intFromBool(!ns.IsActive())})
	return b.Bytes(), nil
}

func namespaceDeletionsTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: tableNamespaceDeletions,
		Indexes: map[string]*memdb.IndexSchema{
			indexID: {
				Name:         indexID,
				AllowMissing: false,
				Unique:       true,
				Indexer: indexerSingle[Query, *pbnamespace.NamespaceDeletionStatus]{
					readIndex:  indexNamespaceFromQuery,
					writeIndex: indexFromNamespaceDeletionStatus,
				},
			},
		},
	}
}

func indexFromNamespaceDeletionStatus(ns *pbnamespace.NamespaceDeletionStatus) ([]byte, error) {
	var b indexBuilder
	b.String(ns.PartitionOrDefault())
	b.String(strings.ToLower(ns.Name))
	return b.Bytes(), nil
}

func (s *Snapshot) Namespaces() (memdb.ResultIterator, error) {
	iter, err := s.tx.Get(tableNamespace, indexID)
	if err != nil {
		return nil, err
	}
	return iter, nil
}

func (r *Restore) Namespace(ns *pbnamespace.Namespace) error {
	if err := r.tx.Insert(tableNamespace, ns); err != nil {
		return fmt.Errorf("failed restoring namespace: %v", err)
	}

	return nil
}

func (s *Snapshot) NamespaceDeletionStatuses() (memdb.ResultIterator, error) {
	iter, err := s.tx.Get(tableNamespaceDeletions, "id")
	if err != nil {
		return nil, err
	}
	return iter, nil
}

func (r *Restore) NamespaceDeletionStatus(status *pbnamespace.NamespaceDeletionStatus) error {
	if err := r.tx.Insert(tableNamespaceDeletions, status); err != nil {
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
func (s *Store) NamespaceRead(ws memdb.WatchSet, q Query) (uint64, *pbnamespace.Namespace, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()

	return namespaceReadTxn(tx, ws, q)
}

// NamespaceList will return a list of all Namespaces both active and deleted.
func (s *Store) NamespaceList(ws memdb.WatchSet, partition string) (uint64, []*pbnamespace.Namespace, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()

	return namespaceListTxn(tx, ws, partition)
}

// NamespaceDelete will remove a Namespace from memdb. This does not remove any linked
// data and should only be called after all the other data associated with a namespace
// has been removed. If other data exists, this will fail to delete the Namespace.
func (s *Store) NamespaceDelete(idx uint64, q Query) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := namespaceDeleteTxn(tx, idx, q); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) NamespaceBatchDelete(idx uint64, req *pbnamespace.NamespaceRaftDeleteRequest) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	for _, name := range req.Names {
		q := Query{Value: name, EnterpriseMeta: acl.EnterpriseMeta{Partition: req.Partition}}
		if err := namespaceDeleteTxn(tx, idx, q); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// NamespaceListDeletionStatus uses the NamespaceDeletionsStatus table entries to return the list of namespaces pending
// deletion.
func (s *Store) NamespaceListDeletionStatus(ws memdb.WatchSet) (uint64, []*pbnamespace.NamespaceDeletionStatus, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()

	return namespaceListDeletionStatusTxn(tx, ws)
}

// NamespaceListDeleted uses the NamespaceDeletionsStatus table entries to return the list of namespaces pending
// deletion.
func (s *Store) NamespaceListDeleted(ws memdb.WatchSet) (uint64, []*pbnamespace.Namespace, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()

	return namespaceListDeletedTxn(tx, ws)
}

func (s *Store) NamespaceDeletionStatus(ws memdb.WatchSet, q Query) (uint64, *pbnamespace.NamespaceDeletionStatus, error) {
	tx := s.db.ReadTxn()
	defer tx.Abort()

	return namespaceDeletionStatusTxn(tx, ws, q)
}

func (s *Store) NamespaceDeletionStatusUpdate(idx uint64, req *pbnamespace.NamespaceRaftDeletionStatusUpdate) error {
	tx := s.db.WriteTxn(idx)
	defer tx.Abort()

	if err := namespaceDeletionStatusUpdateTxn(tx, idx, req); err != nil {
		return err
	}

	return tx.Commit()
}

// namespaceWriteTxn is the inner method used to create or update a single Namespace in the store.
func namespaceWriteTxn(tx WriteTxn, idx uint64, ns *pbnamespace.Namespace, allowMissingPolicyAndRoleIDs bool) error {
	q := Query{Value: ns.Name, EnterpriseMeta: acl.EnterpriseMeta{Partition: ns.PartitionOrDefault()}}
	existingRaw, err := tx.First(tableNamespace, indexID, q)
	if err != nil {
		return fmt.Errorf("failed namespace lookup: %v", err)
	}

	if err := validatePartitionExistence(tx, ns.PartitionOrDefault()); err != nil {
		return fmt.Errorf("cannot insert namespace into invalid partition: %v", err)
	}

	existing, _ := existingRaw.(*pbnamespace.Namespace)

	if existing != nil {
		// prevent modifications to a Namespace marked for deletion
		if !existing.IsActive() {
			return fmt.Errorf("cannot write to namespace %q that is marked for deletion", existing.Name)
		}

		ns.CreateIndex = existing.CreateIndex
	} else {
		// cannot create a policy while simultaneously marking for deletion
		if !ns.IsActive() {
			return fmt.Errorf("Cannot create namespace that is marked for deletion")
		}

		ns.CreateIndex = idx
	}

	ns.ModifyIndex = idx

	if err := resolveNamespaceACLLinks(tx, ns, allowMissingPolicyAndRoleIDs); err != nil {
		return fmt.Errorf("failed validating namespace: %v", err)
	}

	if err := tx.Insert(tableNamespace, ns); err != nil {
		return fmt.Errorf("failed inserting namespace: %v", err)
	}
	if err := tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableNamespace, ns.PartitionOrDefault()), ns.ModifyIndex}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	if !ns.IsActive() {
		// ensure we are tracking deletion progress
		q := Query{Value: ns.Name, EnterpriseMeta: acl.EnterpriseMeta{Partition: ns.Partition}}
		_, existingStatus, err := namespaceDeletionStatusTxn(tx, nil, q)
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
				Partition:   ns.Partition,
			}

			if err := tx.Insert(tableNamespaceDeletions, newStatus); err != nil {
				return fmt.Errorf("failed inserting namespace deletion status: %v", err)
			}

			if err := tx.Insert(tableIndex, &IndexEntry{tableNamespaceDeletions, newStatus.ModifyIndex}); err != nil {
				return fmt.Errorf("failed updating index: %v", err)
			}
		}
	}

	return nil
}

// namespaceReadTxn is the inner method used to retrieve a single Namespace from the store.
func namespaceReadTxn(tx ReadTxn, ws memdb.WatchSet, q Query) (uint64, *pbnamespace.Namespace, error) {
	// Retrieve the namespace.
	watchCh, ns, err := tx.FirstWatch(tableNamespace, indexID, q)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	ws.Add(watchCh)
	if ns == nil {
		// Return the tables index and watch it for changes if the partition doesn't exist
		return maxIndexWatchTxn(tx, ws, partitionedIndexEntryName(tableNamespace, q.PartitionOrDefault())), nil, nil
	}

	fixed, err := fixupNamespaceACLLinks(tx, ns.(*pbnamespace.Namespace))
	if err != nil {
		return 0, nil, err
	}
	return fixed.ModifyIndex, fixed, nil
}

// namespaceListTxn is the inner method used to retrieve all the Namespaces from the store.
func namespaceListTxn(tx ReadTxn, ws memdb.WatchSet, partition string) (uint64, []*pbnamespace.Namespace, error) {
	if partition == "" {
		partition = pbpartition.DefaultName
	}
	iter, err := tx.Get(tableNamespace, indexID+"_prefix", partition)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace table
	// This is sufficient to pick up any changes to namespaces.
	idx := maxIndexWatchTxn(tx, ws, partitionedIndexEntryName(tableNamespace, partition))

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

func namespaceListDeletionStatusTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbnamespace.NamespaceDeletionStatus, error) {
	// NOTE: This function doesn't care about partitions, since there's one
	// namespace deletion routine for all partitions.
	// Everything in the namespace deletions table is pending deletion.
	iter, err := tx.Get(tableNamespaceDeletions, indexID)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace deletions table.
	// This will be noisy as secondary datacenters update there deletion status, but
	// the index entry for vanilla namespaces table is prefix by partition.
	// This is an easier mechanism to get new deletion events.
	idx := maxIndexWatchTxn(tx, ws, tableNamespaceDeletions)

	var result []*pbnamespace.NamespaceDeletionStatus
	for ns := iter.Next(); ns != nil; ns = iter.Next() {
		result = append(result, ns.(*pbnamespace.NamespaceDeletionStatus))
	}

	return idx, result, nil
}

func namespaceListDeletedTxn(tx ReadTxn, ws memdb.WatchSet) (uint64, []*pbnamespace.Namespace, error) {
	// NOTE: This function doesn't care about partitions, since there's one
	// namespace deletion routine for all partitions.
	// Everything in the namespace deletions table is pending deletion.
	iter, err := tx.Get(tableNamespace, indexDeleted, BoolQuery{Value: true})
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace lookup: %v", err)
	}

	// Instead of watching iter.WatchCh() we only need to watch the index entry for the namespace deletions table.
	// This will be noisy as secondary datacenters update there deletion status, but
	// the index entry for vanilla namespaces table is prefix by partition.
	// This is an easier mechanism to get new deletion events.
	idx := maxIndexWatchTxn(tx, ws, tableNamespace)

	var result []*pbnamespace.Namespace
	for ns := iter.Next(); ns != nil; ns = iter.Next() {
		result = append(result, ns.(*pbnamespace.Namespace))
	}

	return idx, result, nil
}

func namespaceDeletionStatusTxn(tx ReadTxn, ws memdb.WatchSet, q Query) (uint64, *pbnamespace.NamespaceDeletionStatus, error) {
	watchCh, raw, err := tx.FirstWatch(tableNamespaceDeletions, indexID, q)
	if err != nil {
		return 0, nil, fmt.Errorf("failed namespace deletion lookup: %v", err)
	}

	ws.Add(watchCh)
	if raw == nil {
		return maxIndexWatchTxn(tx, ws, tableNamespaceDeletions), nil, nil
	}

	status := raw.(*pbnamespace.NamespaceDeletionStatus)

	return status.ModifyIndex, status, nil
}

func namespaceDeletionStatusUpdateTxn(tx WriteTxn, idx uint64, req *pbnamespace.NamespaceRaftDeletionStatusUpdate) error {
	_, existing, err := namespaceDeletionStatusTxn(tx, nil, Query{
		Value:          req.Name,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: req.Partition},
	})
	if err != nil {
		return err
	}

	if existing == nil {
		return fmt.Errorf("Namespace %q is not currently being deleted", req.Name)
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
	newStatus.Statuses[req.UpdatedDatacenter] = req.Status

	if err := tx.Insert(tableNamespaceDeletions, newStatus); err != nil {
		return fmt.Errorf("failed inserting namespace deletion status: %v", err)
	}

	if err := tx.Insert(tableIndex, &IndexEntry{tableNamespaceDeletions, newStatus.ModifyIndex}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	return nil
}

// namespaceDeleteTxn is the inner method used to delete a namespace. This should only be called
// after all the data associated with the Namespace has been deleted.
func namespaceDeleteTxn(tx WriteTxn, idx uint64, q Query) error {
	existing, err := tx.First(tableNamespace, indexID, q)
	if err != nil {
		return fmt.Errorf("failed namespace lookup: %v", err)
	}

	if existing == nil {
		return nil
	}

	var (
		partitionName         = q.PartitionOrDefault()
		partitionBeingDeleted bool
	)
	if partitionName != pbpartition.DefaultName {
		_, partition, err := partitionReadTxn(tx, nil, partitionName)
		if err != nil {
			return err
		}

		if partition != nil && !partition.IsActive() {
			partitionBeingDeleted = true
		}
	}

	if !partitionBeingDeleted {
		if err := allowNamespaceDelete(existing.(*pbnamespace.Namespace)); err != nil {
			return err
		}
	}

	if err := tx.Delete(tableNamespace, existing); err != nil {
		return fmt.Errorf("failed deleting namespace: %v", err)
	}
	if err := tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableNamespace, q.PartitionOrDefault()), idx}); err != nil {
		return fmt.Errorf("failed updating index: %v", err)
	}

	// remove any deletion statuses
	_, status, err := namespaceDeletionStatusTxn(tx, nil, q)
	if err != nil {
		return fmt.Errorf("failed looking up deletion status for namespace %s: %v", q.Value, err)
	}

	if status != nil {
		if err := tx.Delete(tableNamespaceDeletions, status); err != nil {
			return fmt.Errorf("failed removing namespace deletion status: %v", err)
		}

		if err := tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableNamespaceDeletions, q.PartitionOrDefault()), idx}); err != nil {
			return fmt.Errorf("failed updating index: %v", err)
		}
	}

	return nil
}

func validateNamespaceExistenceInPartition(tx ReadTxn, entMeta acl.EnterpriseMeta, restore bool) error {

	// In case partition is non default and namespace is default we still need to check to that the partition exist.
	if entMeta.NamespaceOrDefault() == pbnamespace.DefaultName && entMeta.PartitionOrDefault() == pbnamespace.DefaultName {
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

	if entMeta.NamespaceOrDefault() == pbnamespace.DefaultName {
		return validatePartitionExistence(tx, entMeta.PartitionOrDefault())
	} else {
		q := Query{Value: entMeta.NamespaceOrDefault(), EnterpriseMeta: entMeta}
		_, ns, err := namespaceReadTxn(tx, nil, q)
		if err != nil {
			return err
		}

		if ns == nil || !ns.IsActive() {
			return &NamespaceExistenceError{
				Namespace:          entMeta.NamespaceOrDefault(),
				Partition:          entMeta.PartitionOrDefault(),
				DeletionInProgress: ns != nil,
			}
		}
		return nil

	}
}

func validatePartitionExistence(tx ReadTxn, name string) error {
	if name == pbpartition.DefaultName {
		return nil
	}

	_, partition, err := partitionReadTxn(tx, nil, name)
	if err != nil {
		return err
	}

	if partition == nil || !partition.IsActive() {
		return &PartitionExistenceError{Partition: name, DeletionInProgress: partition != nil}
	}

	return nil
}

func allowNamespaceDelete(ns *pbnamespace.Namespace) error {
	if ns.IsActive() {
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

			if policy != nil && acl.EqualPartitions(ns.Partition, policy.PartitionOrDefault()) {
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
			role, err := getRoleWithTxn(tx, nil, roleID, aclRoleGetByID, nil)

			if err != nil {
				return "", err
			}

			if role != nil && acl.EqualPartitions(ns.Partition, role.PartitionOrDefault()) {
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

		if policy != nil && acl.EqualPartitions(ns.Partition, policy.PartitionOrDefault()) {
			return policy.Name, nil
		}

		return "", nil
	})
	if err != nil {
		return nil, err
	}

	fixedRoles, rolesModified, err := fixupACLLinks(tx, ns.ACLs.RoleDefaults, func(tx ReadTxn, roleID string) (string, error) {
		role, err := getRoleWithTxn(tx, nil, roleID, aclRoleGetByID, nil)

		if err != nil {
			return "", err
		}

		if role != nil && acl.EqualPartitions(ns.Partition, role.PartitionOrDefault()) {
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

	clone := proto.Clone(ns).(*pbnamespace.Namespace)
	clone.ACLs = &pbnamespace.NamespaceACLConfig{
		PolicyDefaults: fixedPolicies,
		RoleDefaults:   fixedRoles,
	}

	return clone, nil
}
