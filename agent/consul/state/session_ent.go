// +build consulent

package state

import (
	"fmt"
	"github.com/hashicorp/consul/agent/agentpb"
	"strings"

	"github.com/hashicorp/consul/agent/structs"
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

func (s *Store) collectNodeSessions(sessions memdb.ResultIterator, entMeta *structs.EnterpriseMeta) structs.Sessions {
	ns := entMeta.NamespaceOrDefault()
	ns = strings.ToLower(ns)

	// Go over all of the sessions and return the ones matching the namespace selector as a slice
	var result structs.Sessions
	for session := sessions.Next(); session != nil; session = sessions.Next() {
		sess := session.(*structs.Session)
		if ns == agentpb.NamespaceWildcardName || sess.Namespace == ns {
			result = append(result, session.(*structs.Session))
		}
	}
	return result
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

	// Insert the check mappings
	for _, checkID := range session.Checks {
		mapping := &sessionCheck{
			Node:    session.Node,
			CheckID: checkID,
			Session: session.ID,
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
