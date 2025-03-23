//go:build consulent

package state

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/private/pbpartition"

	"github.com/hashicorp/consul/types"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

func sessionIndexer() indexerSingleWithPrefix[Query, *structs.Session, any] {
	return indexerSingleWithPrefix[Query, *structs.Session, any]{
		readIndex:   indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex:  indexWithEnterpriseIndexable(indexFromSession),
		prefixIndex: prefixIndexFromQuery,
	}
}

func nodeSessionsIndexer() indexerMulti[singleValueID, *structs.Session] {
	return indexerMulti[singleValueID, *structs.Session]{
		readIndex:       indexWithEnterpriseIndexable(indexFromIDValueLowerCase),
		writeIndexMulti: indexWithWildcardNamespace(indexNodeFromSession),
	}
}

func nodeChecksIndexer() indexerSingle[multiValueID, *sessionCheck] {
	return indexerSingle[multiValueID, *sessionCheck]{
		readIndex:  indexWithPartition(indexFromMultiValueID),
		writeIndex: indexWithPartition(indexFromNodeCheckID),
	}
}

func idCheckIndexer() indexerSingle[*sessionCheck, *sessionCheck] {
	return indexerSingle[*sessionCheck, *sessionCheck]{
		readIndex:  indexWithPartition(indexFromNodeCheckIDSession),
		writeIndex: indexWithPartition(indexFromNodeCheckIDSession),
	}
}

func sessionCheckIndexer() indexerSingle[Query, *sessionCheck] {
	return indexerSingle[Query, *sessionCheck]{
		readIndex:  indexFromQuery,
		writeIndex: indexSessionCheckFromSession,
	}
}

// indexFromNodeCheckID creates an index key from a sessionCheck structure
func indexFromNodeCheckID(e *sessionCheck) ([]byte, error) {
	// this is a special use case, we need to use the checkID enterprise meta to build the index.

	var b indexBuilder
	v := strings.ToLower(e.Node)
	if v == "" {
		return nil, errMissingValueForIndex
	}
	b.String(v)

	v = strings.ToLower(string(e.CheckID.ID))
	if v == "" {
		return nil, errMissingValueForIndex
	}
	b.String(v)
	return b.Bytes(), nil
}

func sessionDeleteWithSession(tx WriteTxn, session *structs.Session, idx uint64) error {
	if err := tx.Delete(tableSessions, session); err != nil {
		return fmt.Errorf("failed deleting session: %s", err)
	}

	// Update the indexes
	err := tx.Insert(tableIndex, &IndexEntry{tableSessions, idx})
	if err != nil {
		return fmt.Errorf("failed updating sessions index: %v", err)
	}

	err = tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableSessions, session.PartitionOrDefault()), idx})
	if err != nil {
		return fmt.Errorf("failed updating sessions index: %v", err)
	}

	err = tx.Insert(tableIndex, &IndexEntry{partitionedAndNamespacedIndexEntryName(tableSessions, &session.EnterpriseMeta), idx})
	if err != nil {
		return fmt.Errorf("failed updating sessions index: %v", err)
	}

	return nil
}

func insertSessionTxn(tx WriteTxn, session *structs.Session, idx uint64, updateMax bool, restore bool) error {
	session.EnterpriseMeta.Normalize()

	if err := validateNamespaceExistenceInPartition(tx, session.EnterpriseMeta, restore); err != nil {
		return fmt.Errorf("cannot insert session into invalid namespace: %v", err)
	}

	if err := tx.Insert(tableSessions, session); err != nil {
		return err
	}

	// Deprecated Checks field does not support namespaces outside of the default
	for _, id := range session.Checks {
		mapping := &sessionCheck{
			Node: session.Node,
			CheckID: structs.CheckID{
				ID:             id,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: pbnamespace.DefaultName, Partition: session.Partition},
			},
			Session:        session.ID,
			EnterpriseMeta: session.EnterpriseMeta,
		}
		if err := tx.Insert(tableSessionChecks, mapping); err != nil {
			return fmt.Errorf("failed inserting session check mapping: %s", err)
		}
	}

	// Since nodes are not namespaced, node checks also are associated with default ns
	for _, id := range session.NodeChecks {
		mapping := &sessionCheck{
			Node: session.Node,
			CheckID: structs.CheckID{
				ID:             types.CheckID(id),
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: pbnamespace.DefaultName, Partition: session.Partition},
			},
			Session:        session.ID,
			EnterpriseMeta: session.EnterpriseMeta,
		}
		if err := tx.Insert(tableSessionChecks, mapping); err != nil {
			return fmt.Errorf("failed inserting session check mapping: %s", err)
		}
	}

	// Insert ServiceChecks in their determined ns
	for _, check := range session.ServiceChecks {
		ns := check.Namespace
		if ns == "" {
			ns = session.Namespace
		}

		mapping := &sessionCheck{
			Node: session.Node,
			CheckID: structs.CheckID{
				ID:             types.CheckID(check.ID),
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: ns, Partition: session.Partition},
			},
			Session:        session.ID,
			EnterpriseMeta: session.EnterpriseMeta,
		}
		if err := tx.Insert(tableSessionChecks, mapping); err != nil {
			return fmt.Errorf("failed inserting session check mapping: %s", err)
		}
	}

	// Update the indexes
	// updateMax is used if restoring from a snapshot, since entries are not guaranteed to be restored in order
	if updateMax {
		if err := indexUpdateMaxTxn(tx, idx, tableSessions); err != nil {
			return fmt.Errorf("failed updating sessions index: %v", err)
		}
		if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableSessions, session.PartitionOrDefault())); err != nil {
			return fmt.Errorf("failed updating sessions index: %v", err)
		}
		if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(tableSessions, &session.EnterpriseMeta)); err != nil {
			return fmt.Errorf("failed updating namespaced sessions index: %v", err)
		}
	} else {
		if err := tx.Insert(tableIndex, &IndexEntry{tableSessions, idx}); err != nil {
			return fmt.Errorf("failed updating sessions index: %v", err)
		}

		if err := tx.Insert(tableIndex, &IndexEntry{partitionedIndexEntryName(tableSessions, session.PartitionOrDefault()), idx}); err != nil {
			return fmt.Errorf("failed updating sessions index: %v", err)
		}

		entry := IndexEntry{partitionedAndNamespacedIndexEntryName(tableSessions, &session.EnterpriseMeta), idx}
		if err := tx.Insert(tableIndex, &entry); err != nil {
			return fmt.Errorf("failed updating namespaced sessions index: %v", err)
		}
	}

	return nil
}

// This wrapper is so that from catalog.go we can fetch all sessions in a node across all namespaces
// without referencing the ent-only pbnamespace.WildcardName
func allNodeSessionsTxn(tx ReadTxn, node string, partition string) (structs.Sessions, error) {
	return nodeSessionsTxn(tx, nil, node, &acl.EnterpriseMeta{Partition: partition, Namespace: pbnamespace.WildcardName})
}

func nodeSessionsTxn(tx ReadTxn,
	ws memdb.WatchSet, node string, entMeta *acl.EnterpriseMeta) (structs.Sessions, error) {
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	sessions, err := tx.Get(tableSessions, indexNode, Query{Value: node, EnterpriseMeta: *entMeta})
	if err != nil {
		return nil, fmt.Errorf("failed session lookup: %s", err)
	}
	ws.Add(sessions.WatchCh())

	var result structs.Sessions
	for session := sessions.Next(); session != nil; session = sessions.Next() {
		result = append(result, session.(*structs.Session))
	}
	return result, nil
}

func validateSessionChecksTxn(tx ReadTxn, session *structs.Session) error {
	// Go over the session checks and ensure they exist.
	for _, checkID := range session.Checks {
		// first check for a check within the sessions namespace
		check, err := tx.First(tableChecks, indexID, NodeCheckQuery{EnterpriseMeta: session.EnterpriseMeta, Node: session.Node, CheckID: string(checkID)})
		if err != nil {
			return fmt.Errorf("failed check lookup: %s", err)
		}

		if check == nil {
			// fallback to looking for a node check
			raw, err := tx.First(tableChecks, indexID, NodeCheckQuery{EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(session.Partition), Node: session.Node, CheckID: string(checkID)})
			if err != nil {
				return fmt.Errorf("failed check lookup: %s", err)
			}

			nodeCheck, ok := raw.(*structs.HealthCheck)
			if ok && nodeCheck != nil && nodeCheck.ServiceID == "" && nodeCheck.ServiceName == "" {
				check = nodeCheck
			}
		}

		if check == nil {
			return fmt.Errorf("Missing check '%s' registration for node %s", checkID, session.Node)
		}

		// Verify that the check is not in critical state
		healthCheck := check.(*structs.HealthCheck)
		if healthCheck.Status == api.HealthCritical && healthCheck.Type != "session" {
			return fmt.Errorf("Check '%s' is in %s state", checkID, healthCheck.Status)
		}
	}

	// Go over the service checks and ensure they exist.
	for _, serviceCheck := range session.ServiceChecks {
		// Use namespace of session if none was provided
		ns := serviceCheck.Namespace
		if ns == "" {
			ns = session.Namespace
		}

		entMeta := acl.EnterpriseMeta{Partition: session.Partition, Namespace: ns}

		check, err := tx.First(tableChecks, indexID, NodeCheckQuery{EnterpriseMeta: entMeta, Node: session.Node, CheckID: serviceCheck.ID})
		if err != nil {
			return fmt.Errorf("failed check lookup: %s", err)
		}
		if check == nil {
			return fmt.Errorf("Missing check '%s' registration for node %s", serviceCheck.ID, session.Node)
		}

		// Verify that the check is not in critical state
		healthCheck := check.(*structs.HealthCheck)
		if healthCheck.Status == api.HealthCritical && healthCheck.Type != "session" {
			return fmt.Errorf("Check '%s' is in %s state", serviceCheck.ID, healthCheck.Status)
		}
	}

	// Go over the node checks and ensure they exist.
	for _, checkID := range session.NodeChecks {
		raw, err := tx.First(tableChecks, indexID, NodeCheckQuery{EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(session.Partition), Node: session.Node, CheckID: checkID})
		if err != nil {
			return fmt.Errorf("failed check lookup: %s", err)
		}
		if raw == nil {
			return fmt.Errorf("Missing check '%s' registration for node %s", checkID, session.Node)
		}

		nodeCheck, ok := raw.(*structs.HealthCheck)
		if !ok {
			return fmt.Errorf("retrieved bad check type: %T", raw)
		}

		// Skip if this is actually a service check
		if nodeCheck.ServiceID != "" && nodeCheck.ServiceName != "" {
			continue
		}

		// Verify that the check is not in critical state
		if nodeCheck.Status == api.HealthCritical && nodeCheck.Type != "session" {
			return fmt.Errorf("Check '%s' is in %s state", checkID, nodeCheck.Status)
		}
	}
	return nil
}

type CheckNamespaceIndex struct {
}

func (index *CheckNamespaceIndex) FromObject(obj interface{}) (bool, []byte, error) {
	v := reflect.ValueOf(obj)
	v = reflect.Indirect(v) // Dereference the pointer if any

	fv := v.FieldByName("CheckID")
	isPtr := fv.Kind() == reflect.Ptr
	fv = reflect.Indirect(fv)
	if !isPtr && !fv.IsValid() || !fv.CanInterface() {
		return false, nil,
			fmt.Errorf("field 'EnterpriseMeta' for %#v is invalid %v ", obj, isPtr)
	}

	checkID, ok := fv.Interface().(structs.CheckID)
	if !ok {
		return false, nil, fmt.Errorf("Field 'EnterpriseMeta' is not of type structs.EnterpriseMeta")
	}

	entMeta := checkID.EnterpriseMeta

	ns := entMeta.Namespace
	if ns == "" {
		ns = pbnamespace.DefaultName
	}

	// ensure it's lowercase
	ns = strings.ToLower(ns)

	// Add the null character as a terminator
	ns += "\x00"
	return true, []byte(ns), nil
}

func (index *CheckNamespaceIndex) FromArgs(args ...interface{}) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("must provide only a single argument")
	}
	arg, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("argument must be a string: %#v", args[0])
	}

	arg = strings.ToLower(arg)

	// Add the null character as a terminator
	arg += "\x00"
	return []byte(arg), nil
}

func (index *CheckNamespaceIndex) PrefixFromArgs(args ...interface{}) ([]byte, error) {
	val, err := index.FromArgs(args...)
	if err != nil {
		return nil, err
	}

	// Strip the null terminator, the rest is a prefix
	n := len(val)
	if n > 0 {
		return val[:n-1], nil
	}
	return val, nil
}

// SessionList returns a slice containing all of the active sessions.
func (s *Store) SessionList(ws memdb.WatchSet, entMeta *acl.EnterpriseMeta) (uint64, structs.Sessions, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	// Get the table index.
	ns := entMeta.NamespaceOrDefault()
	var idx uint64
	if ns == pbnamespace.WildcardName {
		idx = maxIndexTxn(tx, partitionedIndexEntryName(tableSessions, entMeta.PartitionOrDefault()))
	} else {
		idx = maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(tableSessions, entMeta))
	}

	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}

	var result structs.Sessions
	var sessions memdb.ResultIterator
	var err error

	sessions, err = tx.Get(tableSessions, indexID+"_prefix", Query{Value: "", EnterpriseMeta: *entMeta})

	if err != nil {
		return 0, nil, fmt.Errorf("failed session lookup: %s", err)
	}
	ws.Add(sessions.WatchCh())
	// Go over the sessions and create a slice of them.
	for session := sessions.Next(); session != nil; session = sessions.Next() {
		result = append(result, session.(*structs.Session))
	}

	return idx, result, nil
}

// SessionList returns a slice containing all of the active sessions.
func (s *Store) SessionListAll(ws memdb.WatchSet) (uint64, structs.Sessions, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	// Get the table index.

	iter, err := tx.Get(tablePartition, indexID)
	if err != nil {
		return 0, nil, fmt.Errorf("failed partition lookup: %v", err)
	}

	// add partition to the watchSet
	ws.Add(iter.WatchCh())

	var idx uint64

	idx = maxIndexTxn(tx, tableSessions)
	var result structs.Sessions
	for entry := iter.Next(); entry != nil; entry = iter.Next() {
		partition, _ := entry.(*pbpartition.Partition)
		var sessions memdb.ResultIterator

		sessions, err = tx.Get(tableSessions, indexID+"_prefix", Query{Value: "", EnterpriseMeta: *structs.WildcardEnterpriseMetaInPartition(partition.Name)})

		if err != nil {
			return 0, nil, fmt.Errorf("failed session lookup: %s", err)
		}
		ws.Add(sessions.WatchCh())
		// Go over the sessions and create a slice of them.
		for session := sessions.Next(); session != nil; session = sessions.Next() {
			result = append(result, session.(*structs.Session))
		}
	}

	return idx, result, nil
}

func maxIndexTxnSessions(tx *memdb.Txn, entMeta *acl.EnterpriseMeta) uint64 {
	var idx uint64
	ns := entMeta.NamespaceOrDefault()
	if ns == pbnamespace.WildcardName {
		idx = maxIndexTxn(tx, partitionedIndexEntryName(tableSessions, entMeta.PartitionOrDefault()))
	} else {
		idx = maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(tableSessions, entMeta))
	}
	return idx
}
