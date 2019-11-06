// +build consulent

package state

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
)

// configTableSchema returns a new table schema used to store global
// config entries.
func configTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: configTableName,
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Kind",
							Lowercase: true,
						},
						&memdb.StringFieldIndex{
							Field:     "Name",
							Lowercase: true,
						},
					},
				},
			},
			"kind": &memdb.IndexSchema{
				Name:         "kind",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&memdb.StringFieldIndex{
							Field:     "Kind",
							Lowercase: true,
						},
						&NamespaceIndex{},
					},
				},
			},
			"link": &memdb.IndexSchema{
				Name:         "link",
				AllowMissing: true,
				Unique:       false,
				Indexer:      &ConfigEntryLinkIndex{},
			},
			"namespace": &memdb.IndexSchema{
				Name:         "namespace",
				AllowMissing: false,
				Unique:       false,
				Indexer:      &NamespaceIndex{},
			},
		},
	}
}

func (s *Store) firstConfigEntryWithTxn(tx *memdb.Txn,
	kind, name string, entMeta *structs.EnterpriseMeta) (interface{}, error) {

	return tx.First(configTableName, "id", entMeta.NamespaceOrDefault(), kind, name)
}

func (s *Store) firstWatchConfigEntryWithTxn(tx *memdb.Txn,
	kind, name string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {

	return tx.FirstWatch(configTableName, "id", entMeta.NamespaceOrDefault(), kind, name)
}

func (s *Store) insertConfigEntryWithTxn(tx *memdb.Txn, conf structs.ConfigEntry) error {
	entMeta := conf.GetEnterpriseMeta()

	if conf == nil {
		return fmt.Errorf("cannot insert nil config entry")
	}

	// Normalize the namespace value using reflect, since there are many different config entry types.
	ps := reflect.ValueOf(conf)
	entry := ps.Elem()
	nsField := entry.FieldByName("Namespace")
	ns := strings.ToLower(entMeta.NamespaceOrDefault())
	nsField.SetString(ns)

	if err := s.validateNamespaceExistence(tx, ns); err != nil {
		return fmt.Errorf("cannot insert config entry into invalid namespace: %v", err)
	}

	return tx.Insert(configTableName, conf)
}

func getAllConfigEntriesWithTxn(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	if entMeta.NamespaceOrDefault() == "*" {
		return tx.Get(configTableName, "id")
	}
	return tx.Get(configTableName, "namespace", entMeta.NamespaceOrDefault())
}

func getConfigEntryKindsWithTxn(tx *memdb.Txn,
	kind string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == "*" {
		return tx.Get(configTableName, "kind_prefix", kind)
	}
	return tx.Get(configTableName, "kind", kind, ns)
}
