// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
)

// servicesTableSchema returns a new table schema used to store information
// about services.
func servicesTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "services",
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Node",
							Lowercase: true,
						},
						&memdb.StringFieldIndex{
							Field:     "ServiceID",
							Lowercase: true,
						},
					},
				},
			},
			"node": &memdb.IndexSchema{
				Name:         "node",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Node",
					Lowercase: true,
				},
			},
			"service": &memdb.IndexSchema{
				Name:         "service",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "ServiceName",
							Lowercase: true,
						},
					},
				},
			},
			"connect": &memdb.IndexSchema{
				Name:         "connect",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&IndexConnectService{},
					},
				},
			},
			"kind": &memdb.IndexSchema{
				Name:         "kind",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.CompoundMultiIndex{
					Indexes: []memdb.Indexer{
						&namespaceMultiIndex{},
						&IndexServiceKind{},
					},
				},
			},
		},
	}
}

// checksTableSchema returns a new table schema used for storing and indexing
// health check information. Health checks have a number of different attributes
// we want to filter by, so this table is a bit more complex.
func checksTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "checks",
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Node",
							Lowercase: true,
						},
						&memdb.StringFieldIndex{
							Field:     "CheckID",
							Lowercase: true,
						},
					},
				},
			},
			"status": &memdb.IndexSchema{
				Name:         "status",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.CompoundMultiIndex{
					Indexes: []memdb.Indexer{
						&namespaceMultiIndex{},
						&memdb.StringFieldIndex{
							Field:     "Status",
							Lowercase: false,
						},
					},
				},
			},
			"service": &memdb.IndexSchema{
				Name:         "service",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "ServiceName",
							Lowercase: true,
						},
					},
				},
			},
			"node": &memdb.IndexSchema{
				Name:         "node",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Node",
					Lowercase: true,
				},
			},
			"node_service_check": &memdb.IndexSchema{
				Name:         "node_service_check",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Node",
							Lowercase: true,
						},
						&memdb.FieldSetIndex{
							Field: "ServiceID",
						},
					},
				},
			},
			"node_service": &memdb.IndexSchema{
				Name:         "node_service",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&namespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Node",
							Lowercase: true,
						},
						&memdb.StringFieldIndex{
							Field:     "ServiceID",
							Lowercase: true,
						},
					},
				},
			},
		},
	}
}

func serviceIndexName(name string, entMeta *structs.EnterpriseMeta) string {
	return namespacedIndexEntryName(entMeta.NamespaceOrDefault(), fmt.Sprintf("service.%s", name))
}

func serviceKindIndexName(kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) string {
	base := ""
	switch kind {
	case structs.ServiceKindTypical:
		// needs a special case here
		base = "service_kind.typical"
	default:
		base = "service_kind." + string(kind)
	}

	ns := entMeta.NamespaceOrDefault()
	if ns == agentpb.NamespaceWildcardName {
		return base
	}

	return namespacedIndexEntryName(entMeta.NamespaceOrDefault(), base)
}

func namespacedIndexEntryName(ns string, entry string) string {
	return fmt.Sprintf("namespace.%s:%s", ns, entry)
}

func (s *Store) catalogUpdateServicesIndexes(tx *memdb.Txn, idx uint64, entMeta *structs.EnterpriseMeta) error {
	ns := entMeta.NamespaceOrDefault()

	// overall services index
	if err := indexUpdateMaxTxn(tx, idx, "services"); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// namespace index
	if err := indexUpdateMaxTxn(tx, idx, namespacedIndexEntryName(ns, "services")); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func (s *Store) catalogUpdateServiceKindIndexes(tx *memdb.Txn, kind structs.ServiceKind, idx uint64, entMeta *structs.EnterpriseMeta) error {
	// service-kind index
	if err := indexUpdateMaxTxn(tx, idx, serviceKindIndexName(kind, structs.WildcardEnterpriseMeta())); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// namespaced service-kind index
	if err := indexUpdateMaxTxn(tx, idx, serviceKindIndexName(kind, entMeta)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func (s *Store) catalogUpdateServiceIndexes(tx *memdb.Txn, serviceName string, idx uint64, entMeta *structs.EnterpriseMeta) error {
	// per-service index
	if err := indexUpdateMaxTxn(tx, idx, serviceIndexName(serviceName, entMeta)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func (s *Store) catalogUpdateServiceExtinctionIndex(tx *memdb.Txn, idx uint64, entMeta *structs.EnterpriseMeta) error {
	if err := tx.Insert("index", &IndexEntry{serviceLastExtinctionIndexName, idx}); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	index := namespacedIndexEntryName(entMeta.NamespaceOrDefault(), serviceLastExtinctionIndexName)
	if err := tx.Insert("index", &IndexEntry{index, idx}); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}
	return nil
}

func (s *Store) catalogInsertService(tx *memdb.Txn, svc *structs.ServiceNode) error {
	// ensure that the Namespace is always non-empty within the state store
	svc.EnterpriseMeta.Normalize()

	// Insert the service and update the index
	if err := tx.Insert("services", svc); err != nil {
		return fmt.Errorf("failed inserting service: %s", err)
	}

	if err := s.catalogUpdateServicesIndexes(tx, svc.ModifyIndex, &svc.EnterpriseMeta); err != nil {
		return err
	}

	if err := s.catalogUpdateServiceIndexes(tx, svc.ServiceName, svc.ModifyIndex, &svc.EnterpriseMeta); err != nil {
		return err
	}

	if err := s.catalogUpdateServiceKindIndexes(tx, svc.ServiceKind, svc.ModifyIndex, &svc.EnterpriseMeta); err != nil {
		return err
	}
	return nil
}

func (s *Store) catalogServicesMaxIndex(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) uint64 {
	ns := entMeta.NamespaceOrDefault()
	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "services")
	} else {
		return maxIndexTxn(tx, namespacedIndexEntryName(ns, "services"))
	}
}

func (s *Store) catalogServiceMaxIndex(tx *memdb.Txn, serviceName string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	ns := entMeta.NamespaceOrDefault()
	if ns == agentpb.NamespaceWildcardName {
		return nil, nil, fmt.Errorf("Must provide a Namespace to lookup the services index entry")
	}

	return tx.FirstWatch("index", "id", serviceIndexName(serviceName, entMeta))
}

func (s *Store) catalogServiceKindMaxIndex(tx *memdb.Txn, ws memdb.WatchSet, kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) uint64 {
	return maxIndexWatchTxn(tx, ws, serviceKindIndexName(kind, entMeta))
}

func (s *Store) catalogServiceList(tx *memdb.Txn, entMeta *structs.EnterpriseMeta, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		if !allowWildcard {
			return nil, fmt.Errorf("Cannot list all services with the wildcard namespace")
		}
		return tx.Get("services", "id")
	} else {
		return tx.Get("services", "id_prefix", ns, "")
	}
}

func (s *Store) catalogServiceListByKind(tx *memdb.Txn, kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	return tx.Get("services", "kind", entMeta.NamespaceOrDefault(), string(kind))
}

func (s *Store) catalogServiceListByNode(tx *memdb.Txn, node string, entMeta *structs.EnterpriseMeta, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		if !allowWildcard {
			return nil, fmt.Errorf("Cannot list services by node with the wildcard namespace")
		}
		return tx.Get("services", "node", node)
	} else {
		return tx.Get("services", "id_prefix", ns, node, "")
	}
}

func (s *Store) catalogServiceNodeList(tx *memdb.Txn, name string, index string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return nil, fmt.Errorf("Cannot list nodes for a service with a wildcard namespace")
	}

	return tx.Get("services", index, ns, name)
}

func (s *Store) catalogServiceLastExtinctionIndex(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (interface{}, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return tx.First("index", "id", serviceLastExtinctionIndexName)
	} else {
		return tx.First("index", "id", namespacedIndexEntryName(ns, serviceLastExtinctionIndexName))
	}
}

func (s *Store) catalogMaxIndex(tx *memdb.Txn, entMeta *structs.EnterpriseMeta, checks bool) uint64 {
	return s.catalogMaxIndexWatch(tx, nil, entMeta, checks)
}

func (s *Store) catalogMaxIndexWatch(tx *memdb.Txn, ws memdb.WatchSet, entMeta *structs.EnterpriseMeta, checks bool) uint64 {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		if checks {
			return maxIndexWatchTxn(tx, ws, "nodes", "services", "checks")
		}
		return maxIndexWatchTxn(tx, ws, "nodes", "services")
	} else {
		// node.checks will be updated when checks not associated with services for a node are updated.
		if checks {
			return maxIndexWatchTxn(tx, ws, "nodes", namespacedIndexEntryName(ns, "services"), "node.checks", namespacedIndexEntryName(ns, "checks"))
		}
		return maxIndexWatchTxn(tx, ws, "nodes", namespacedIndexEntryName(ns, "services"))
	}
}

func (s *Store) catalogUpdateCheckIndexes(tx *memdb.Txn, idx uint64, entMeta *structs.EnterpriseMeta) error {
	// update the universal index entry
	if err := indexUpdateMaxTxn(tx, idx, "checks"); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// update the per-namespace index entry
	if err := indexUpdateMaxTxn(tx, idx, namespacedIndexEntryName(entMeta.NamespaceOrDefault(), "checks")); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}
	return nil
}

func (s *Store) catalogChecksMaxIndex(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) uint64 {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "checks")
	} else {
		return maxIndexTxn(tx, namespacedIndexEntryName(ns, "checks"))
	}
}

func (s *Store) catalogListChecksByNode(tx *memdb.Txn, node string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	iter, err := tx.Get("checks", "node", node)
	if err != nil {
		return nil, err
	} else if ns == agentpb.NamespaceWildcardName {
		return iter, nil
	}

	// wrap the iterator in a filter for either node level checks or service checks in the namespace
	return memdb.NewFilterIterator(iter, func(raw interface{}) bool {
		hc := raw.(*structs.HealthCheck)
		// node level checks are universal
		// service level checks must match the namespace
		if hc.ServiceID == "" || hc.NamespaceOrDefault() == ns {
			return false
		}
		return true
	}), nil
}

func (s *Store) catalogListChecksByService(tx *memdb.Txn, service string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return nil, fmt.Errorf("Cannot list checks for a service with a wildcard namespace")
	}

	return tx.Get("checks", "service", ns, service)
}

func (s *Store) catalogListChecksInState(tx *memdb.Txn, state string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	// simpler than normal due to the use of the CompoundMultiIndex
	return tx.Get("checks", "status", entMeta.NamespaceOrDefault(), state)
}

func (s *Store) catalogListChecks(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return tx.Get("checks", "id")
	} else {
		return tx.Get("checks", "id_prefix", ns, "")
	}
}

func (s *Store) catalogListNodeChecks(tx *memdb.Txn, node string) (memdb.ResultIterator, error) {
	return tx.Get("checks", "node_service_check", agentpb.NamespaceDefaultName, node, false)
}

func (s *Store) catalogListServiceChecks(tx *memdb.Txn, node string, service string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return nil, fmt.Errorf("Cannot list checks for a service with a wildcard namespace")
	}

	return tx.Get("checks", "node_service", ns, node, service)
}

func (s *Store) catalogInsertCheck(tx *memdb.Txn, chk *structs.HealthCheck, idx uint64) error {
	chk.EnterpriseMeta.Normalize()

	// Insert the check
	if err := tx.Insert("checks", chk); err != nil {
		return fmt.Errorf("failed inserting check: %v", err)
	}

	if err := s.catalogUpdateCheckIndexes(tx, idx, &chk.EnterpriseMeta); err != nil {
		return err
	}

	return nil
}

func (s *Store) catalogChecksForNodeService(tx *memdb.Txn, node string, service string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return nil, fmt.Errorf("Cannot list checks for a service instance with a wildcard namespace")
	}

	return tx.Get("checks", "node_service", ns, node, service)
}

func (s *Store) validateRegisterRequestTxn(tx *memdb.Txn, args *structs.RegisterRequest) (*structs.EnterpriseMeta, error) {
	args.EnterpriseMeta.Normalize()

	namespaces := make(map[string]*structs.EnterpriseMeta)
	if args.Service != nil {
		args.Service.Merge(&args.EnterpriseMeta)
		args.Service.EnterpriseMeta.Normalize()

		ns := args.Service.NamespaceOrDefault()
		// ensure the namespace of the service being registered exists
		if err := s.validateNamespaceExistence(tx, ns); err != nil {
			return nil, err
		}

		// ensure we don't allow registering mesh-gateway services in non-default namespaces
		if ns != agentpb.NamespaceDefaultName && args.Service.Kind == structs.ServiceKindMeshGateway {
			return nil, fmt.Errorf("Services with kind \"mesh-gateway\" can only be registered in the %q namespace", agentpb.NamespaceDefaultName)
		}

		namespaces[ns] = &args.Service.EnterpriseMeta
	}

	if args.Check != nil {
		args.Check.Merge(&args.EnterpriseMeta)
		args.Check.EnterpriseMeta.Normalize()

		ns := args.Check.NamespaceOrDefault()
		// validate the namespace of the check being registered exists
		if err := s.validateNamespaceExistence(tx, ns); err != nil {
			return nil, err
		}

		// validate that node level checks only use the default namespace
		if args.Check.ServiceID == "" && args.Check.ServiceName == "" && args.Check.NamespaceOrDefault() != agentpb.NamespaceDefaultName {
			return nil, fmt.Errorf("Node level checks cannot exist outside of the %s namespace", agentpb.NamespaceDefaultName)
		} else if args.Check.ServiceID != "" || args.Check.ServiceName != "" {
			namespaces[ns] = &args.Check.EnterpriseMeta
		}
	}

	for _, chk := range args.Checks {
		chk.Merge(&args.EnterpriseMeta)
		chk.EnterpriseMeta.Normalize()
		ns := chk.NamespaceOrDefault()
		// validate the namespace of the check being registered exists
		if err := s.validateNamespaceExistence(tx, ns); err != nil {
			return nil, err
		}

		// validate that node level checks only use the default namespace
		if chk.ServiceID == "" && chk.ServiceName == "" && chk.NamespaceOrDefault() != agentpb.NamespaceDefaultName {
			return nil, fmt.Errorf("Node level checks cannot exist outside of the %s namespace", agentpb.NamespaceDefaultName)
		} else if chk.ServiceID != "" || chk.ServiceName != "" {
			namespaces[ns] = &chk.EnterpriseMeta
		}
	}

	// This might seem like an arbitrary limitation but it simplifies the other validations particular with regards to ACLs
	// Without this we would have to iterate through all the checks in a registration request, fill the authz context with
	// each separate namespace and ensure the permission is granted in the correct namespace. That is a lot of namespace
	// specific logic that would be spilling over. Instead we just ensure that a register request only affects one namespace
	// and that way the ACL checking can fill the authz context with the register requests once and use it for all the checks.
	if len(namespaces) > 1 {
		return nil, fmt.Errorf("Cannot register services and checks for multiple namespaces in one registration request")
	} else if len(namespaces) == 0 {
		// no ns means that only the node is being registered - which is always in the default namespace
		return structs.DefaultEnterpriseMeta(), nil
	} else {
		for _, entMeta := range namespaces {
			return entMeta, nil
		}
	}
	return nil, nil
}

func (s *Store) ValidateRegisterRequest(args *structs.RegisterRequest) (*structs.EnterpriseMeta, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.validateRegisterRequestTxn(tx, args)
}
