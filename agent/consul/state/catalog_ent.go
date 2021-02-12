// +build consulent

package state

import (
	"fmt"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func addEnterpriseIndexTableServices(table *memdb.TableSchema) {
	addNamespaceIndex(table.Indexes[indexService])
	addNamespaceIndex(table.Indexes[indexConnect])
	addNamespaceWildcardIndex(table.Indexes[indexKind])
}

func addEnterpriseIndexTableChecks(table *memdb.TableSchema) {
	addNamespaceIndex(table.Indexes[indexID])
	addNamespaceWildcardIndex(table.Indexes[indexStatus])
	addNamespaceIndex(table.Indexes[indexService])
}

func indexNodeServiceFromHealthCheck(raw interface{}) ([]byte, error) {
	hc, ok := raw.(*structs.HealthCheck)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.HealthCheck index", raw)
	}

	if hc.Node == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(hc.EnterpriseMeta.NamespaceOrDefault())
	b.String(strings.ToLower(hc.Node))
	b.String(strings.ToLower(hc.ServiceID))
	return b.Bytes(), nil
}

func indexFromNodeServiceQuery(arg interface{}) ([]byte, error) {
	q, ok := arg.(NodeServiceQuery)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for NodeServiceQuery index", arg)
	}

	ns := q.EnterpriseMeta.NamespaceOrDefault()
	// TODO: the wildcard namespace seems to be handled differently in some cases.
	// For the checks.node_service index it was explicitly erroring (even though
	// it wouldn't return any results anyway).
	// For the services.id index it was expected no error, and for the results to
	// be empty.
	// Is there a reason for this inconsistency? Either way it seems safe.
	//
	//if ns == pbnamespace.WildcardName {
	//	return nil, fmt.Errorf("the wildcard namespace is not indexed")
	//}

	var b indexBuilder
	b.String(ns)
	b.String(strings.ToLower(q.Node))
	b.String(strings.ToLower(q.Service))
	return b.Bytes(), nil
}

func prefixIndexFromQuery(arg interface{}) ([]byte, error) {
	var b indexBuilder
	switch v := arg.(type) {
	case structs.EnterpriseMeta:
		b.String(v.NamespaceOrDefault())
		return b.Bytes(), nil
	case Query:
		b.String(v.NamespaceOrDefault())
		b.String(strings.ToLower(v.Value))
		return b.Bytes(), nil
	}

	return nil, fmt.Errorf("unexpected type %T for NodeServiceQuery prefix index", arg)
}

func indexFromNode(raw interface{}) ([]byte, error) {
	n, ok := raw.(*structs.Node)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.Node index", raw)
	}

	if n.Node == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	// TODO(domains): b.String(n.EnterpriseMeta.DomainOrDefault())
	b.String(strings.ToLower(n.Node))
	return b.Bytes(), nil
}

// indexFromNodeQuery builds an index key where Query.Value is lowercase, and is
// a required value.
// This indexer is specific to Nodes because nodes, unlike other entities, are
// not namespaced.
func indexFromNodeQuery(arg interface{}) ([]byte, error) {
	q, ok := arg.(Query)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for Query index", arg)
	}

	var b indexBuilder
	// TODO(domains): b.String(q.EnterpriseMeta.DomainOrDefault())
	b.String(strings.ToLower(q.Value))
	return b.Bytes(), nil
}

func indexFromNodeIdentity(raw interface{}) ([]byte, error) {
	n, ok := raw.(interface {
		NodeIdentity() structs.Identity
	})
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for index, type must provide NodeIdentity()", raw)
	}

	id := n.NodeIdentity()
	if id.ID == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	// TODO: b.String(n.NodeEnterpriseMeta.NamespaceOrDefault())
	b.String(strings.ToLower(id.ID))
	return b.Bytes(), nil
}

func indexFromServiceNode(raw interface{}) ([]byte, error) {
	n, ok := raw.(*structs.ServiceNode)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.ServiceNode index", raw)
	}

	if n.Node == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(n.EnterpriseMeta.NamespaceOrDefault())
	b.String(strings.ToLower(n.Node))
	b.String(strings.ToLower(n.ServiceID))
	return b.Bytes(), nil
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
	if err := tx.Insert("index", &IndexEntry{indexServiceExtinction, idx}); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	index := namespacedIndexEntryName(entMeta.NamespaceOrDefault(), indexServiceExtinction)
	if err := tx.Insert("index", &IndexEntry{index, idx}); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}
	return nil
}

func catalogInsertService(tx WriteTxn, svc *structs.ServiceNode) error {
	// ensure that the Namespace is always non-empty within the state store
	svc.EnterpriseMeta.Normalize()

	// Insert the service and update the index
	if err := tx.Insert(tableServices, svc); err != nil {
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

// TODO: remove
func catalogServiceList(tx ReadTxn, entMeta *structs.EnterpriseMeta, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMeta()
	}

	if ns == pbnamespace.WildcardName {
		if !allowWildcard {
			return nil, fmt.Errorf("Cannot list all services with the wildcard namespace")
		}
		return tx.Get(tableServices, indexID)
	}
	return tx.Get(tableServices, indexID+"_prefix", *entMeta)
}

func catalogServiceListByKind(tx ReadTxn, kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	return tx.Get("services", "kind", entMeta.NamespaceOrDefault(), string(kind))
}

func catalogServiceListByNode(tx ReadTxn, node string, entMeta *structs.EnterpriseMeta, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	// TODO: accept non-pointer value for entMeta
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMeta()
	}

	if ns == pbnamespace.WildcardName {
		if !allowWildcard {
			return nil, fmt.Errorf("Cannot list services by node with the wildcard namespace")
		}
		return tx.Get(tableServices, indexNode, Query{Value: node, EnterpriseMeta: *entMeta})
	} else {
		return tx.Get(tableServices, indexID+"_prefix", Query{EnterpriseMeta: *entMeta, Value: node})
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
		return tx.First("index", "id", indexServiceExtinction)
	} else {
		return tx.First("index", "id", namespacedIndexEntryName(ns, indexServiceExtinction))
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

func catalogListChecksByNode(tx ReadTxn, q Query) (memdb.ResultIterator, error) {
	ns := q.EnterpriseMeta.NamespaceOrDefault()

	iter, err := tx.Get(tableChecks, indexNode, q)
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
