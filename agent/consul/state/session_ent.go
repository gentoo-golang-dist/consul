// +build consulent

package state

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/consul/types"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/go-memdb"
)

func sessionIndexer() *memdb.CompoundIndex {
	return &memdb.CompoundIndex{
		Indexes: []memdb.Indexer{
			&memdb.StringFieldIndex{
				Field: "Namespace",
			},
			&memdb.UUIDFieldIndex{
				Field: "ID",
			},
		},
	}
}

func nodeSessionsIndexer() *memdb.CompoundMultiIndex {
	return &memdb.CompoundMultiIndex{
		Indexes: []memdb.Indexer{
			&namespaceMultiIndex{},
			&memdb.StringFieldIndex{
				Field:     "Node",
				Lowercase: true,
			},
		},
	}
}

func nodeChecksIndexer() *memdb.CompoundIndex {
	return &memdb.CompoundIndex{
		Indexes: []memdb.Indexer{
			&CheckNamespaceIndex{},
			&memdb.StringFieldIndex{
				Field:     "Node",
				Lowercase: true,
			},
			&CheckIDIndex{},
		},
	}
}

func (s *Store) sessionDeleteWithSession(tx *memdb.Txn, session *structs.Session, idx uint64) error {
	if err := tx.Delete("sessions", session); err != nil {
		return fmt.Errorf("failed deleting session: %s", err)
	}

	// Update the indexes
	err := tx.Insert("index", &IndexEntry{"sessions", idx})
	if err != nil {
		return fmt.Errorf("failed updating sessions index: %v", err)
	}

	err = tx.Insert("index", &IndexEntry{sessionNamespaceIndexName(session.Namespace), idx})
	if err != nil {
		return fmt.Errorf("failed updating sessions index: %v", err)
	}

	return nil
}

func (s *Store) insertSessionTxn(tx *memdb.Txn, session *structs.Session, idx uint64, updateMax bool) error {
	session.Namespace = session.EnterpriseMeta.NamespaceOrDefault()
	session.Namespace = strings.ToLower(session.Namespace)

	if err := s.validateNamespaceExistence(tx, session.Namespace); err != nil {
		return fmt.Errorf("cannot insert session into invalid namespace: %v", err)
	}

	if err := tx.Insert("sessions", session); err != nil {
		return err
	}

	// Deprecated Checks field does not support namespaces outside of the default
	for _, id := range session.Checks {
		mapping := &sessionCheck{
			Node: session.Node,
			CheckID: structs.CheckID{
				ID:             id,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: agentpb.NamespaceDefaultName},
			},
			Session:        session.ID,
			EnterpriseMeta: session.EnterpriseMeta,
		}
		if err := tx.Insert("session_checks", mapping); err != nil {
			return fmt.Errorf("failed inserting session check mapping: %s", err)
		}
	}

	// Since nodes are not namespaced, node checks also are associated with default ns
	for _, id := range session.NodeChecks {
		mapping := &sessionCheck{
			Node: session.Node,
			CheckID: structs.CheckID{
				ID:             types.CheckID(id),
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: agentpb.NamespaceDefaultName},
			},
			Session:        session.ID,
			EnterpriseMeta: session.EnterpriseMeta,
		}
		if err := tx.Insert("session_checks", mapping); err != nil {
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
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: ns},
			},
			Session:        session.ID,
			EnterpriseMeta: session.EnterpriseMeta,
		}
		if err := tx.Insert("session_checks", mapping); err != nil {
			return fmt.Errorf("failed inserting session check mapping: %s", err)
		}
	}

	// Update the indexes
	// updateMax is used if restoring from a snapshot, since entries are not guaranteed to be restored in order
	if updateMax {
		if err := indexUpdateMaxTxn(tx, idx, "sessions"); err != nil {
			return fmt.Errorf("failed updating sessions index: %v", err)
		}
		if err := indexUpdateMaxTxn(tx, idx, sessionNamespaceIndexName(session.Namespace)); err != nil {
			return fmt.Errorf("failed updating namespaced sessions index: %v", err)
		}
	} else {
		if err := tx.Insert("index", &IndexEntry{"sessions", idx}); err != nil {
			return fmt.Errorf("failed updating sessions index: %v", err)
		}

		entry := IndexEntry{sessionNamespaceIndexName(session.Namespace), idx}
		if err := tx.Insert("index", &entry); err != nil {
			return fmt.Errorf("failed updating namespaced sessions index: %v", err)
		}
	}

	return nil
}

// This wrapper is so that from catalog.go we can fetch all sessions in a node across all namespaces
// without referencing the ent-only agentpb.NamespaceWildcardName
func (s *Store) allNodeSessionsTxn(tx *memdb.Txn, node string) (structs.Sessions, error) {
	return s.nodeSessionsTxn(tx, nil, node, &structs.EnterpriseMeta{Namespace: agentpb.NamespaceWildcardName})
}

func (s *Store) nodeSessionsTxn(tx *memdb.Txn,
	ws memdb.WatchSet, node string, entMeta *structs.EnterpriseMeta) (structs.Sessions, error) {

	sessions, err := tx.Get("sessions", "node", entMeta.NamespaceOrDefault(), node)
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

func (s *Store) sessionMaxIndex(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) uint64 {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "sessions")
	}
	return maxIndexTxn(tx, sessionNamespaceIndexName(ns))
}

func sessionNamespaceIndexName(ns string) string {
	return fmt.Sprintf("sessions.%s", ns)
}

func (s *Store) validateSessionChecksTxn(tx *memdb.Txn, session *structs.Session) error {
	// Go over the session checks and ensure they exist.
	for _, checkID := range session.Checks {
		// first check for a check within the sessions namespace
		_, check, err := firstWatchCompoundWithTxn(tx, "checks", "id", &session.EnterpriseMeta, session.Node, string(checkID))
		if err != nil {
			return fmt.Errorf("failed check lookup: %s", err)
		}

		if check == nil {
			// fallback to looking for a node check
			_, raw, err := firstWatchCompoundWithTxn(tx, "checks", "id", structs.DefaultEnterpriseMeta(), session.Node, string(checkID))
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
		status := check.(*structs.HealthCheck).Status
		if status == api.HealthCritical {
			return fmt.Errorf("Check '%s' is in %s state", checkID, status)
		}
	}

	// Go over the service checks and ensure they exist.
	for _, serviceCheck := range session.ServiceChecks {
		// Use namespace of session if none was provided
		ns := serviceCheck.Namespace
		if ns == "" {
			ns = session.Namespace
		}
		entMeta := structs.EnterpriseMeta{Namespace: ns}

		_, check, err := firstWatchCompoundWithTxn(tx, "checks", "id", &entMeta, session.Node, serviceCheck.ID)
		if err != nil {
			return fmt.Errorf("failed check lookup: %s", err)
		}
		if check == nil {
			return fmt.Errorf("Missing check '%s' registration for node %s", serviceCheck.ID, session.Node)
		}

		// Verify that the check is not in critical state
		status := check.(*structs.HealthCheck).Status
		if status == api.HealthCritical {
			return fmt.Errorf("Check '%s' is in %s state", serviceCheck.ID, status)
		}
	}

	// Go over the node checks and ensure they exist.
	for _, checkID := range session.NodeChecks {
		_, raw, err := firstWatchCompoundWithTxn(tx, "checks", "id", structs.DefaultEnterpriseMeta(), session.Node, string(checkID))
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
		if nodeCheck.Status == api.HealthCritical {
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
		ns = agentpb.NamespaceDefaultName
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
