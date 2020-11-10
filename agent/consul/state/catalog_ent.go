// +build consulent

package state

import (
	"fmt"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

// servicesTableSchema returns a new table schema used to store information
// about services.
func servicesTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "services",
		Indexes: map[string]*memdb.IndexSchema{
			"id": {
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
			"node": {
				Name:         "node",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Node",
					Lowercase: true,
				},
			},
			"service": {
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
			"connect": {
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
			"kind": {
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
			"id": {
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
			"status": {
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
			"service": {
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
			"node": {
				Name:         "node",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.StringFieldIndex{
					Field:     "Node",
					Lowercase: true,
				},
			},
			"node_service_check": {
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
			"node_service": {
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
	if ns == pbnamespace.WildcardName {
		return base
	}

	return namespacedIndexEntryName(entMeta.NamespaceOrDefault(), base)
}

func namespacedIndexEntryName(ns string, entry string) string {
	return fmt.Sprintf("namespace.%s:%s", ns, entry)
}

func catalogUpdateServicesIndexes(tx WriteTxn, idx uint64, entMeta *structs.EnterpriseMeta) error {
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

func catalogUpdateServiceKindIndexes(tx WriteTxn, kind structs.ServiceKind, idx uint64, entMeta *structs.EnterpriseMeta) error {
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

func catalogUpdateServiceIndexes(tx WriteTxn, serviceName string, idx uint64, entMeta *structs.EnterpriseMeta) error {
	// per-service index
	if err := indexUpdateMaxTxn(tx, idx, serviceIndexName(serviceName, entMeta)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func catalogUpdateServiceExtinctionIndex(tx WriteTxn, idx uint64, entMeta *structs.EnterpriseMeta) error {
	if err := tx.Insert("index", &IndexEntry{serviceLastExtinctionIndexName, idx}); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	index := namespacedIndexEntryName(entMeta.NamespaceOrDefault(), serviceLastExtinctionIndexName)
	if err := tx.Insert("index", &IndexEntry{index, idx}); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}
	return nil
}

func catalogInsertService(tx WriteTxn, svc *structs.ServiceNode) error {
	// ensure that the Namespace is always non-empty within the state store
	svc.EnterpriseMeta.Normalize()

	// Insert the service and update the index
	if err := tx.Insert("services", svc); err != nil {
		return fmt.Errorf("failed inserting service: %s", err)
	}

	if err := catalogUpdateServicesIndexes(tx, svc.ModifyIndex, &svc.EnterpriseMeta); err != nil {
		return err
	}

	if err := catalogUpdateServiceIndexes(tx, svc.ServiceName, svc.ModifyIndex, &svc.EnterpriseMeta); err != nil {
		return err
	}

	if err := catalogUpdateServiceKindIndexes(tx, svc.ServiceKind, svc.ModifyIndex, &svc.EnterpriseMeta); err != nil {
		return err
	}
	return nil
}

func catalogServicesMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) uint64 {
	ns := entMeta.NamespaceOrDefault()
	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, "services")
	} else {
		return maxIndexTxn(tx, namespacedIndexEntryName(ns, "services"))
	}
}

func catalogServiceMaxIndex(tx ReadTxn, serviceName string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	ns := entMeta.NamespaceOrDefault()
	if ns == pbnamespace.WildcardName {
		return nil, nil, fmt.Errorf("Must provide a Namespace to lookup the services index entry")
	}

	return tx.FirstWatch("index", "id", serviceIndexName(serviceName, entMeta))
}

func catalogServiceKindMaxIndex(tx ReadTxn, ws memdb.WatchSet, kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) uint64 {
	return maxIndexWatchTxn(tx, ws, serviceKindIndexName(kind, entMeta))
}

func catalogServiceList(tx ReadTxn, entMeta *structs.EnterpriseMeta, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		if !allowWildcard {
			return nil, fmt.Errorf("Cannot list all services with the wildcard namespace")
		}
		return tx.Get("services", "id")
	} else {
		return tx.Get("services", "id_prefix", ns, "")
	}
}

func catalogServiceListByKind(tx ReadTxn, kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	return tx.Get("services", "kind", entMeta.NamespaceOrDefault(), string(kind))
}

func catalogServiceListByNode(tx ReadTxn, node string, entMeta *structs.EnterpriseMeta, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		if !allowWildcard {
			return nil, fmt.Errorf("Cannot list services by node with the wildcard namespace")
		}
		return tx.Get("services", "node", node)
	} else {
		return tx.Get("services", "id_prefix", ns, node, "")
	}
}

func catalogServiceNodeList(tx ReadTxn, name string, index string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return nil, fmt.Errorf("Cannot list nodes for a service with a wildcard namespace")
	}

	return tx.Get("services", index, ns, name)
}

func catalogServiceLastExtinctionIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) (interface{}, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return tx.First("index", "id", serviceLastExtinctionIndexName)
	} else {
		return tx.First("index", "id", namespacedIndexEntryName(ns, serviceLastExtinctionIndexName))
	}
}

func catalogMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta, checks bool) uint64 {
	return catalogMaxIndexWatch(tx, nil, entMeta, checks)
}

func catalogMaxIndexWatch(tx ReadTxn, ws memdb.WatchSet, entMeta *structs.EnterpriseMeta, checks bool) uint64 {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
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

func catalogUpdateCheckIndexes(tx WriteTxn, idx uint64, entMeta *structs.EnterpriseMeta) error {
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

func catalogChecksMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) uint64 {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, "checks")
	} else {
		return maxIndexTxn(tx, namespacedIndexEntryName(ns, "checks"))
	}
}

func catalogListChecksByNode(tx ReadTxn, node string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	iter, err := tx.Get("checks", "node", node)
	if err != nil {
		return nil, err
	} else if ns == pbnamespace.WildcardName {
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

func catalogListChecksByService(tx ReadTxn, service string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return nil, fmt.Errorf("Cannot list checks for a service with a wildcard namespace")
	}

	return tx.Get("checks", "service", ns, service)
}

func catalogListChecksInState(tx ReadTxn, state string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	// simpler than normal due to the use of the CompoundMultiIndex
	return tx.Get("checks", "status", entMeta.NamespaceOrDefault(), state)
}

func catalogListChecks(tx ReadTxn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return tx.Get("checks", "id")
	} else {
		return tx.Get("checks", "id_prefix", ns, "")
	}
}

func catalogListNodeChecks(tx ReadTxn, node string) (memdb.ResultIterator, error) {
	return tx.Get("checks", "node_service_check", pbnamespace.DefaultName, node, false)
}

func catalogListServiceChecks(tx ReadTxn, node string, service string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return nil, fmt.Errorf("Cannot list checks for a service with a wildcard namespace")
	}

	return tx.Get("checks", "node_service", ns, node, service)
}

func catalogInsertCheck(tx WriteTxn, chk *structs.HealthCheck, idx uint64) error {
	chk.EnterpriseMeta.Normalize()

	// Insert the check
	if err := tx.Insert("checks", chk); err != nil {
		return fmt.Errorf("failed inserting check: %v", err)
	}

	if err := catalogUpdateCheckIndexes(tx, idx, &chk.EnterpriseMeta); err != nil {
		return err
	}

	return nil
}

func catalogChecksForNodeService(tx ReadTxn, node string, service string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return nil, fmt.Errorf("Cannot list checks for a service instance with a wildcard namespace")
	}

	return tx.Get("checks", "node_service", ns, node, service)
}

func validateRegisterRequestTxn(tx ReadTxn, args *structs.RegisterRequest, restore bool) (*structs.EnterpriseMeta, error) {
	args.EnterpriseMeta.Normalize()

	namespaces := make(map[string]*structs.EnterpriseMeta)
	if args.Service != nil {
		args.Service.Merge(&args.EnterpriseMeta)
		args.Service.EnterpriseMeta.Normalize()

		ns := args.Service.NamespaceOrDefault()
		// ensure the namespace of the service being registered exists
		if err := validateNamespaceExistence(tx, ns, restore); err != nil {
			return nil, err
		}

		// ensure we don't allow registering mesh-gateway services in non-default namespaces
		if ns != pbnamespace.DefaultName && args.Service.Kind == structs.ServiceKindMeshGateway {
			return nil, fmt.Errorf("Services with kind \"mesh-gateway\" can only be registered in the %q namespace", pbnamespace.DefaultName)
		}

		namespaces[ns] = &args.Service.EnterpriseMeta
	}

	if args.Check != nil {
		args.Check.Merge(&args.EnterpriseMeta)
		args.Check.EnterpriseMeta.Normalize()

		ns := args.Check.NamespaceOrDefault()
		// validate the namespace of the check being registered exists
		if err := validateNamespaceExistence(tx, ns, restore); err != nil {
			return nil, err
		}

		// validate that node level checks only use the default namespace
		if args.Check.ServiceID == "" && args.Check.ServiceName == "" && args.Check.NamespaceOrDefault() != pbnamespace.DefaultName {
			return nil, fmt.Errorf("Node level checks cannot exist outside of the %s namespace", pbnamespace.DefaultName)
		} else if args.Check.ServiceID != "" || args.Check.ServiceName != "" {
			namespaces[ns] = &args.Check.EnterpriseMeta
		}
	}

	for _, chk := range args.Checks {
		chk.Merge(&args.EnterpriseMeta)
		chk.EnterpriseMeta.Normalize()
		ns := chk.NamespaceOrDefault()
		// validate the namespace of the check being registered exists
		if err := validateNamespaceExistence(tx, ns, restore); err != nil {
			return nil, err
		}

		// validate that node level checks only use the default namespace
		if chk.ServiceID == "" && chk.ServiceName == "" && chk.NamespaceOrDefault() != pbnamespace.DefaultName {
			return nil, fmt.Errorf("Node level checks cannot exist outside of the %s namespace", pbnamespace.DefaultName)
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

	return validateRegisterRequestTxn(tx, args, false)
}
