//go:build consulent
// +build consulent

package state

import (
	"fmt"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func addEnterpriseIndexTableGatewayServices(table *memdb.TableSchema) {
}

func addEnterpriseIndexTableMeshTopology(table *memdb.TableSchema) {
}

func addEnterpriseIndexTableServiceVirtualIPs(table *memdb.TableSchema) {
}

func addEnterpriseIndexTableKindServiceNames(table *memdb.TableSchema) {
}

func indexFromKindServiceName(arg interface{}) ([]byte, error) {
	var b indexBuilder

	switch n := arg.(type) {
	case KindServiceNameQuery:
		b.String(n.PartitionOrDefault())
		b.String(n.NamespaceOrDefault())
		b.String(strings.ToLower(string(n.Kind)))
		b.String(strings.ToLower(n.Name))
		return b.Bytes(), nil

	case *KindServiceName:
		b.String(n.Service.PartitionOrDefault())
		b.String(n.Service.NamespaceOrDefault())
		b.String(strings.ToLower(string(n.Kind)))
		b.String(strings.ToLower(n.Service.Name))
		return b.Bytes(), nil

	default:
		return nil, fmt.Errorf("type must be KindServiceNameQuery or *KindServiceName: %T", arg)
	}
}

func addEnterpriseIndexTableNodes(table *memdb.TableSchema) {
	table.Indexes[indexID].Indexer = indexerSingleWithPrefix{
		readIndex:   indexWithEnterpriseIndexableNoNamespace(indexFromQuery, validateNotWildcardPartition),
		writeIndex:  indexFromNodeEnterprise,
		prefixIndex: prefixIndexFromQueryNoNamespace,
	}

	table.Indexes[indexUUID].Indexer = indexerSingleWithPrefix{
		readIndex:   indexWithEnterpriseIndexableNoNamespace(indexFromUUIDQuery, validateNotWildcardPartition),
		writeIndex:  indexIDFromNodeEnterprise,
		prefixIndex: prefixIndexFromUUIDQueryNoNamespace,
	}

	table.Indexes[indexMeta].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexableNoNamespace(indexFromKeyValueQuery, validateNotWildcardPartition),
		writeIndexMulti: indexMetaFromNodeEnterprise,
	}
}

func addEnterpriseIndexTableServices(table *memdb.TableSchema) {
	// TODO(partition): prevent wildcard partitions?
	table.Indexes[indexID].Indexer = indexerSingleWithPrefix{
		readIndex:   indexWithEnterpriseIndexable(indexFromNodeServiceQuery, validateNotWildcardNamespace),
		writeIndex:  indexWithEnterpriseIndexable(indexFromServiceNode),
		prefixIndex: prefixIndexFromQuery,
	}

	table.Indexes[indexNode].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexableNoNamespace(indexFromQuery, validateNotWildcardPartition),
		writeIndex: indexWithEnterpriseIndexableNoNamespace(indexFromNodeIdentity),
	}

	table.Indexes[indexService].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex: indexWithEnterpriseIndexable(indexServiceNameFromServiceNode),
	}

	table.Indexes[indexConnect].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex: indexWithEnterpriseIndexable(indexConnectNameFromServiceNode),
	}

	table.Indexes[indexKind].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromQuery),
		writeIndexMulti: indexWithWildcardNamespace(indexKindFromServiceNode),
	}
}

func addEnterpriseIndexTableChecks(table *memdb.TableSchema) {
	table.Indexes[indexID].Indexer = indexerSingleWithPrefix{
		readIndex:   indexWithEnterpriseIndexable(indexFromNodeCheckQuery),
		writeIndex:  indexWithEnterpriseIndexable(indexFromHealthCheck),
		prefixIndex: prefixIndexFromQuery,
	}

	table.Indexes[indexStatus].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromQuery),
		writeIndexMulti: indexWithWildcardNamespace(indexStatusFromHealthCheck),
	}

	table.Indexes[indexService].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex: indexWithEnterpriseIndexable(indexServiceNameFromHealthCheck),
	}

	table.Indexes[indexNode].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexableNoNamespace(indexFromQuery, validateNotWildcardPartition),
		writeIndex: indexWithEnterpriseIndexableNoNamespace(indexFromNodeIdentity),
	}

	table.Indexes[indexNodeService].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromNodeServiceQuery),
		writeIndexMulti: indexWithWildcardNamespace(indexNodeServiceFromHealthCheck),
	}
}

func indexFromNodeEnterprise(raw interface{}) ([]byte, error) {
	n, ok := raw.(*structs.Node)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.Node index", raw)
	}

	if n.Node == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(n.PartitionOrDefault())
	b.String(strings.ToLower(n.Node))
	return b.Bytes(), nil
}

func indexIDFromNodeEnterprise(raw interface{}) ([]byte, error) {
	n, ok := raw.(*structs.Node)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.Node index", raw)
	}

	if n.ID == "" {
		return nil, errMissingValueForIndex
	}

	v, err := uuidStringToBytes(string(n.ID))
	if err != nil {
		return nil, err
	}

	var b indexBuilder
	b.String(n.PartitionOrDefault())
	b.Raw(v)
	return b.Bytes(), nil
}

func indexMetaFromNodeEnterprise(raw interface{}) ([][]byte, error) {
	n, ok := raw.(*structs.Node)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.Node index", raw)
	}

	// NOTE: this is case-sensitive!

	vals := make([][]byte, 0, len(n.Meta))
	for key, val := range n.Meta {
		if key == "" {
			continue
		}

		var b indexBuilder
		b.String(n.PartitionOrDefault())
		b.String(key)
		b.String(val)
		vals = append(vals, b.Bytes())
	}
	if len(vals) == 0 {
		return nil, errMissingValueForIndex
	}

	return vals, nil
}

func serviceIndexName(name string, entMeta *structs.EnterpriseMeta) string {
	return partitionedAndNamespacedIndexEntryName(fmt.Sprintf("service.%s", name), entMeta)
}

func serviceKindIndexName(kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) string {
	base := "service_kind." + kind.Normalized()

	if ns := entMeta.NamespaceOrDefault(); ns == pbnamespace.WildcardName {
		return partitionedIndexEntryName(base, entMeta.PartitionOrDefault())
	}

	return partitionedAndNamespacedIndexEntryName(base, entMeta)
}

func partitionedAndNamespacedIndexEntryName(entry string, entMeta *structs.EnterpriseMeta) string {
	return fmt.Sprintf("partition.%s:namespace.%s:%s", entMeta.PartitionOrDefault(), entMeta.NamespaceOrDefault(), entry)
}

func partitionedIndexEntryName(entry string, partition string) string {
	return fmt.Sprintf("partition.%s:%s", partition, entry)
}

func catalogUpdateNodesIndexes(tx WriteTxn, idx uint64, entMeta *structs.EnterpriseMeta) error {
	ap := entMeta.PartitionOrDefault()

	// overall nodes index
	if err := indexUpdateMaxTxn(tx, idx, tableNodes); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// partition index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableNodes, ap)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

// Deprecated: likely you want partitionedAndNamespacedIndexEntryName
func namespacedIndexEntryName(namespace string, entry string) string {
	return fmt.Sprintf("namespace.%s:%s", namespace, entry)
}

func catalogUpdateServicesIndexes(tx WriteTxn, idx uint64, entMeta *structs.EnterpriseMeta) error {
	// overall services index
	if err := indexUpdateMaxTxn(tx, idx, tableServices); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// update the per-partition index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableServices, entMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// partition+namespace index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(tableServices, entMeta)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func catalogUpdateServiceKindIndexes(tx WriteTxn, kind structs.ServiceKind, idx uint64, entMeta *structs.EnterpriseMeta) error {
	// service-kind index
	if err := indexUpdateMaxTxn(tx, idx, serviceKindIndexName(kind, entMeta.WithWildcardNamespace())); err != nil {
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
	if err := indexUpdateMaxTxn(tx, idx, indexServiceExtinction); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	// update the per-partition index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(indexServiceExtinction, entMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(indexServiceExtinction, entMeta)); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	return nil
}

func catalogInsertNode(tx WriteTxn, node *structs.Node) error {
	// ensure that the Partition is always non-empty within the state store
	node.Partition = structs.PartitionOrDefault(node.Partition)

	// Insert the node and update the index.
	if err := tx.Insert(tableNodes, node); err != nil {
		return fmt.Errorf("failed inserting node: %s", err)
	}

	if err := catalogUpdateNodesIndexes(tx, node.ModifyIndex, node.GetEnterpriseMeta()); err != nil {
		return err
	}

	// Update the node's service indexes as the node information is included
	// in health queries and we would otherwise miss node updates in some cases
	// for those queries.
	if err := updateAllServiceIndexesOfNode(tx, node.ModifyIndex, node.Node, node.GetEnterpriseMeta()); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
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

func catalogNodesMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) uint64 {
	return maxIndexTxn(tx, partitionedIndexEntryName(tableNodes, entMeta.PartitionOrDefault()))
}

func catalogServicesMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) uint64 {
	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableServices, entMeta.PartitionOrDefault()))
	}

	return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(tableServices, entMeta))
}

func catalogServiceMaxIndex(tx ReadTxn, serviceName string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	ns := entMeta.NamespaceOrDefault()
	if ns == pbnamespace.WildcardName {
		return nil, nil, fmt.Errorf("Must provide a Namespace to lookup the services index entry")
	}

	return tx.FirstWatch(tableIndex, "id", serviceIndexName(serviceName, entMeta))
}

func catalogServiceKindMaxIndex(tx ReadTxn, ws memdb.WatchSet, kind structs.ServiceKind, entMeta *structs.EnterpriseMeta) uint64 {
	return maxIndexWatchTxn(tx, ws, serviceKindIndexName(kind, entMeta))
}

func catalogServiceListNoWildcard(tx ReadTxn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()
	if ns == pbnamespace.WildcardName {
		return nil, fmt.Errorf("Cannot list all services with the wildcard namespace")
	}
	return tx.Get(tableServices, indexID+"_prefix", entMeta)
}

func catalogServiceListByNode(tx ReadTxn, node string, entMeta *structs.EnterpriseMeta, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	// TODO: accept non-pointer value for entMeta
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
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

func catalogServiceLastExtinctionIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) (interface{}, error) {
	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return tx.First(tableIndex, "id", partitionedIndexEntryName(indexServiceExtinction, entMeta.PartitionOrDefault()))
	}

	return tx.First(tableIndex, "id", partitionedAndNamespacedIndexEntryName(indexServiceExtinction, entMeta))
}

func catalogMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta, checks bool) uint64 {
	return catalogMaxIndexWatch(tx, nil, entMeta, checks)
}

func catalogMaxIndexWatch(tx ReadTxn, ws memdb.WatchSet, entMeta *structs.EnterpriseMeta, checks bool) uint64 {
	ap := entMeta.PartitionOrDefault()
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		// Any namespace in a SINGLE partition.

		if checks {
			return maxIndexWatchTxn(tx, ws,
				partitionedIndexEntryName(tableNodes, ap),
				partitionedIndexEntryName(tableServices, ap),
				partitionedIndexEntryName(tableChecks, ap),
			)
		}
		return maxIndexWatchTxn(tx, ws,
			partitionedIndexEntryName(tableNodes, ap),
			partitionedIndexEntryName(tableServices, ap),
		)
	}

	// A SINGLE namespace in a SINGLE partition.

	if checks {
		return maxIndexWatchTxn(tx, ws,
			partitionedIndexEntryName(tableNodes, ap),
			partitionedAndNamespacedIndexEntryName(tableServices, entMeta),
			partitionedAndNamespacedIndexEntryName(tableChecks, entMeta),
		)
	}

	return maxIndexWatchTxn(tx, ws,
		partitionedIndexEntryName(tableNodes, ap),
		partitionedAndNamespacedIndexEntryName(tableServices, entMeta),
	)
}

func catalogUpdateCheckIndexes(tx WriteTxn, idx uint64, entMeta *structs.EnterpriseMeta) error {
	// update the universal index entry
	if err := indexUpdateMaxTxn(tx, idx, tableChecks); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// update the per-partition index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableChecks, entMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	// update the per-partition+namespace index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(tableChecks, entMeta)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func catalogChecksMaxIndex(tx ReadTxn, entMeta *structs.EnterpriseMeta) uint64 {
	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableChecks, entMeta.PartitionOrDefault()))
	}

	return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(tableChecks, entMeta))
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

func catalogInsertCheck(tx WriteTxn, chk *structs.HealthCheck, idx uint64) error {
	chk.EnterpriseMeta.Normalize()

	// Insert the check
	if err := tx.Insert(tableChecks, chk); err != nil {
		return fmt.Errorf("failed inserting check: %v", err)
	}

	if err := catalogUpdateCheckIndexes(tx, idx, &chk.EnterpriseMeta); err != nil {
		return err
	}

	return nil
}

func validateRegisterRequestTxn(tx ReadTxn, args *structs.RegisterRequest, restore bool) (*structs.EnterpriseMeta, error) {
	args.EnterpriseMeta.Normalize()

	var (
		partitions = make(map[string]struct{})
		namespaces = make(map[string]*structs.EnterpriseMeta)
	)
	if args.Service != nil {
		args.Service.Merge(&args.EnterpriseMeta)
		args.Service.EnterpriseMeta.Normalize()

		ns := args.Service.NamespaceOrDefault()
		// ensure the namespace of the service being registered exists
		if err := validateNamespaceExistenceInPartition(tx, args.Service.EnterpriseMeta, restore); err != nil {
			return nil, err
		}

		ap := args.Service.PartitionOrDefault()
		// ensure the partition of the service being registered exists
		if err := validatePartitionExistence(tx, ap); err != nil {
			return nil, fmt.Errorf("cannot insert service into invalid partition: %v", err)
		}
		partitions[ap] = struct{}{}

		// ensure we don't allow registering mesh-gateway services in non-default namespaces
		if ns != pbnamespace.DefaultName && args.Service.Kind == structs.ServiceKindMeshGateway {
			return nil, fmt.Errorf("Services with kind \"mesh-gateway\" can only be registered in the %q namespace", pbnamespace.DefaultName)
		}

		namespaces[ns] = &args.Service.EnterpriseMeta
	}

	validateCheck := func(chk *structs.HealthCheck) error {
		chk.Merge(&args.EnterpriseMeta)
		chk.EnterpriseMeta.Normalize()
		ns := chk.NamespaceOrDefault()
		// validate the namespace of the check being registered exists
		if err := validateNamespaceExistenceInPartition(tx, chk.EnterpriseMeta, restore); err != nil {
			return err
		}

		ap := chk.PartitionOrDefault()
		// ensure the partition of the check being registered exists
		if err := validatePartitionExistence(tx, ap); err != nil {
			return fmt.Errorf("cannot insert check into invalid partition: %v", err)
		}
		partitions[ap] = struct{}{}

		// validate that node level checks only use the default namespace
		if chk.ServiceID == "" && chk.ServiceName == "" && chk.NamespaceOrDefault() != pbnamespace.DefaultName {
			return fmt.Errorf("Node level checks cannot exist outside of the %s namespace", pbnamespace.DefaultName)
		} else if chk.ServiceID != "" || chk.ServiceName != "" {
			namespaces[ns] = &chk.EnterpriseMeta
		}
		return nil
	}

	if args.Check != nil {
		if err := validateCheck(args.Check); err != nil {
			return nil, err
		}
	}
	for _, chk := range args.Checks {
		if err := validateCheck(chk); err != nil {
			return nil, err
		}
	}

	{
		// ensure the partition of the node being registered exists
		ap := args.PartitionOrDefault()
		if err := validatePartitionExistence(tx, ap); err != nil {
			return nil, fmt.Errorf("cannot insert node into invalid partition: %v", err)
		}
		partitions[ap] = struct{}{}
	}

	if len(partitions) > 1 {
		return nil, fmt.Errorf("Cannot register services and checks for multiple partitions in one registration request")
	} else if len(partitions) == 0 {
		return nil, fmt.Errorf("No partitions are present on the registration request; this makes no sense")
	}

	var partition string
	for partition = range partitions {
	}

	// This might seem like an arbitrary limitation but it simplifies the other validations particular with regards to ACLs
	// Without this we would have to iterate through all the checks in a registration request, fill the authz context with
	// each separate namespace and ensure the permission is granted in the correct namespace. That is a lot of namespace
	// specific logic that would be spilling over. Instead we just ensure that a register request only affects one namespace
	// and that way the ACL checking can fill the authz context with the register requests once and use it for all the checks.
	if len(namespaces) > 1 {
		return nil, fmt.Errorf("Cannot register services and checks for multiple namespaces in one registration request")
	} else if len(namespaces) == 0 {
		// No namespace means that only the node is being registered - which is
		// outside of any namespace.
		//
		// We can safely reset the request so that it properly reflects what
		// should be happening.
		args.EnterpriseMeta = *structs.DefaultEnterpriseMetaInPartition(partition)
		return &args.EnterpriseMeta, nil
	} else {
		for _, entMeta := range namespaces {
			return entMeta, nil
		}
		return nil, nil
	}
}

func (s *Store) ValidateRegisterRequest(args *structs.RegisterRequest) (*structs.EnterpriseMeta, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return validateRegisterRequestTxn(tx, args, false)
}
