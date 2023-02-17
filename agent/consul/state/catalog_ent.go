//go:build consulent
// +build consulent

package state

import (
	"fmt"
	"strings"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

func addEnterpriseIndexTableGatewayServices(table *memdb.TableSchema) {
}

func addEnterpriseIndexTableMeshTopology(table *memdb.TableSchema) {
}

func addEnterpriseIndexTableServiceVirtualIPs(table *memdb.TableSchema) {
}

func addEnterpriseIndexTableKindServiceNames(table *memdb.TableSchema) {
	table.Indexes[indexKind] = &memdb.IndexSchema{
		Name:         indexKind,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerMulti[enterpriseIndexable, enterpriseIndexable]{
			readIndex:       indexWithEnterpriseIndexable(indexFromKindServiceNameKindOnly),
			writeIndexMulti: indexWithWildcardNamespaceAndPartition(indexFromKindServiceNameKindOnly),
		},
	}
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
	table.Indexes[indexID].Indexer = indexerSingleWithPrefix[Query, *structs.Node, any]{
		readIndex:   indexWithPartition(indexWithPeerName(indexFromQuery), validateNotWildcardPartition),
		writeIndex:  indexWithPartitionNoOps(indexWithPeerName(indexFromNode)),
		prefixIndex: prefixIndexFromQueryWithPeerNoNamespace,
	}

	table.Indexes[indexUUID].Indexer = indexerSingleWithPrefix[Query, *structs.Node, any]{
		readIndex:   indexWithPartition(indexWithPeerName(indexFromUUIDQuery), validateNotWildcardPartition),
		writeIndex:  indexWithPartitionNoOps(indexWithPeerName(indexIDFromNode)),
		prefixIndex: prefixIndexFromUUIDQueryWithPeerNoNamespace,
	}

	table.Indexes[indexMeta].Indexer = indexerMulti[KeyValueQuery, *structs.Node]{
		readIndex:       indexWithPartition(indexWithPeerName(indexFromKeyValueQuery), validateNotWildcardPartition),
		writeIndexMulti: multiIndexWithPartitionNoOps(multiIndexWithPeerName(indexMetaFromNode)),
	}
}

func addEnterpriseIndexTableServices(table *memdb.TableSchema) {
	table.Indexes[indexID].Indexer = indexerSingleWithPrefix[NodeServiceQuery, *structs.ServiceNode, any]{
		readIndex:   indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromNodeServiceQuery, validateNotWildcardNamespace))),
		writeIndex:  indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromServiceNode))),
		prefixIndex: prefixIndexFromQueryWithPeer,
	}

	table.Indexes[indexNode].Indexer = indexerSingle[Query, nodeIdentifier]{
		readIndex:  indexWithPartition(indexWithPeerName(indexFromQuery), validateNotWildcardPartition),
		writeIndex: indexWithPartition(indexWithPeerName(indexFromNodeIdentity)),
	}

	table.Indexes[indexService].Indexer = indexerSingle[Query, *structs.ServiceNode]{
		readIndex:  indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromQuery, validateNotWildcardNamespace))),
		writeIndex: indexWithPartition(indexWithPeerName(indexWithNamespace(indexServiceNameFromServiceNode))),
	}

	table.Indexes[indexConnect].Indexer = indexerSingle[Query, *structs.ServiceNode]{
		readIndex:  indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromQuery, validateNotWildcardNamespace))),
		writeIndex: indexWithPartition(indexWithPeerName(indexWithNamespace(indexConnectNameFromServiceNode))),
	}

	table.Indexes[indexKind].Indexer = indexerMulti[Query, *structs.ServiceNode]{
		readIndex:       indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromQuery))),
		writeIndexMulti: multiIndexWithPartition(multiIndexWithPeerName(indexWithWildcardNamespaceOnly(indexKindFromServiceNode))),
	}
}

func addEnterpriseIndexTableChecks(table *memdb.TableSchema) {
	table.Indexes[indexID].Indexer = indexerSingleWithPrefix[NodeCheckQuery, *structs.HealthCheck, any]{
		readIndex:   indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromNodeCheckQuery))),
		writeIndex:  indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromHealthCheck))),
		prefixIndex: prefixIndexFromQueryWithPeer,
	}

	table.Indexes[indexStatus].Indexer = indexerMulti[Query, *structs.HealthCheck]{
		readIndex:       indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromQuery))),
		writeIndexMulti: multiIndexWithPartition(multiIndexWithPeerName(indexWithWildcardNamespaceOnly(indexStatusFromHealthCheck))),
	}

	table.Indexes[indexService].Indexer = indexerSingle[Query, *structs.HealthCheck]{
		readIndex:  indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromQuery, validateNotWildcardNamespace))),
		writeIndex: indexWithPartition(indexWithPeerName(indexWithNamespace(indexServiceNameFromHealthCheck))),
	}

	table.Indexes[indexNode].Indexer = indexerSingle[Query, nodeIdentifier]{
		readIndex:  indexWithPartition(indexWithPeerName(indexFromQuery), validateNotWildcardPartition),
		writeIndex: indexWithPartition(indexWithPeerName(indexFromNodeIdentity)),
	}

	table.Indexes[indexNodeService].Indexer = indexerMulti[NodeServiceQuery, *structs.HealthCheck]{
		readIndex:       indexWithPartition(indexWithPeerName(indexWithNamespace(indexFromNodeServiceQuery))),
		writeIndexMulti: multiIndexWithPartition(multiIndexWithPeerName(indexWithWildcardNamespaceOnly(indexNodeServiceFromHealthCheck))),
	}
}

func serviceIndexName(name string, entMeta *acl.EnterpriseMeta, peerName string) string {
	return partitionedPeeredNamespacedIndexEntryName(fmt.Sprintf("service.%s", name), entMeta, peerName)
}

func nodeIndexName(name string, entMeta *acl.EnterpriseMeta, peerName string) string {
	return partitionedAndPeeredIndexEntryName(fmt.Sprintf("node.%s", name), entMeta.PartitionOrDefault(), peerName)
}

// TODO(peering_indexes): remove in favor of direct calls to *IndexEntryName
func serviceKindIndexName(kind structs.ServiceKind, entMeta *acl.EnterpriseMeta, peerName string) string {
	base := "service_kind." + kind.Normalized()

	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return partitionedAndPeeredIndexEntryName(base, entMeta.PartitionOrDefault(), peerName)
	}
	return partitionedPeeredNamespacedIndexEntryName(base, entMeta, peerName)
}

func catalogUpdateNodesIndexes(tx WriteTxn, idx uint64, entMeta *acl.EnterpriseMeta, peerName string) error {
	ap := entMeta.PartitionOrDefault()

	// update the overall index entry for snapshot and ListNodes RPC
	if err := indexUpdateMaxTxn(tx, idx, tableNodes); err != nil {
		return fmt.Errorf("failed updating index for nodes table: %w", err)
	}

	// partition+peering index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndPeeredIndexEntryName(tableNodes, ap, peerName)); err != nil {
		return fmt.Errorf("failed updating partitioned+peered index for nodes table: %w", err)
	}

	return nil
}

// catalogUpdateNodeIndexes upserts the max index for a single node
func catalogUpdateNodeIndexes(tx WriteTxn, idx uint64, nodeName string, entMeta *acl.EnterpriseMeta, peerName string) error {
	if err := indexUpdateMaxTxn(tx, idx, nodeIndexName(nodeName, entMeta, peerName)); err != nil {
		return fmt.Errorf("failed updating node index: %w", err)
	}

	return nil
}

// catalogUpdateServicesIndexes upserts the max index for the entire services table with varying levels
// of granularity (no-op if `idx` is lower than what exists for that index key):
//   - all services
//   - all services in a specified partition and peer (including internal)
//   - all services in a specified partition, peer, and namespace
func catalogUpdateServicesIndexes(tx WriteTxn, idx uint64, entMeta *acl.EnterpriseMeta, peerName string) error {
	// update the overall index entry for snapshot
	if err := indexUpdateMaxTxn(tx, idx, tableServices); err != nil {
		return fmt.Errorf("failed updating index for services table: %s", err)
	}

	// update the partition/peername index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndPeeredIndexEntryName(tableServices, entMeta.PartitionOrDefault(), peerName)); err != nil {
		return fmt.Errorf("failed updating partitioned and peered index for services table: %w", err)
	}

	// update the partition/peername/namespace index
	if err := indexUpdateMaxTxn(tx, idx, partitionedPeeredNamespacedIndexEntryName(tableServices, entMeta, peerName)); err != nil {
		return fmt.Errorf("failed updating partitioned, peered, and namespaced index for services table: %w", err)
	}

	return nil
}

// catalogUpdateServiceKindIndexes upserts the max index for the ServiceKind with varying levels
// of granularity (no-op if `idx` is lower than what exists for that index key):
//   - all services of ServiceKind in a specified partition and peer (including internal)
//   - all services of ServiceKind in a specified partition, peer, and namespace
func catalogUpdateServiceKindIndexes(tx WriteTxn, idx uint64, kind structs.ServiceKind, entMeta *acl.EnterpriseMeta, peerName string) error {
	base := "service_kind." + kind.Normalized()

	// partition/peername index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndPeeredIndexEntryName(base, entMeta.PartitionOrDefault(), peerName)); err != nil {
		return fmt.Errorf("failed updating partitioned and peered index for service kind: %s", err)
	}

	// partition/peername/namespace index
	if err := indexUpdateMaxTxn(tx, idx, partitionedPeeredNamespacedIndexEntryName(base, entMeta, peerName)); err != nil {
		return fmt.Errorf("failed updating partitioned, peered, and namespaced index for service kind: %s", err)
	}

	return nil
}

func catalogUpdateServiceIndexes(tx WriteTxn, idx uint64, serviceName string, entMeta *acl.EnterpriseMeta, peerName string) error {
	// per-service index
	if err := indexUpdateMaxTxn(tx, idx, serviceIndexName(serviceName, entMeta, peerName)); err != nil {
		return fmt.Errorf("failed updating index: %s", err)
	}

	return nil
}

func catalogUpdateServiceExtinctionIndex(tx WriteTxn, idx uint64, entMeta *acl.EnterpriseMeta, peerName string) error {
	// update the partition+peer index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndPeeredIndexEntryName(indexServiceExtinction, entMeta.PartitionOrDefault(), peerName)); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	// update the partition+peer+namespace index
	if err := indexUpdateMaxTxn(tx, idx, partitionedPeeredNamespacedIndexEntryName(indexServiceExtinction, entMeta, peerName)); err != nil {
		return fmt.Errorf("failed updating missing service extinction index: %s", err)
	}

	return nil
}

func catalogUpdateNodeExtinctionIndex(tx WriteTxn, idx uint64, entMeta *acl.EnterpriseMeta, peerName string) error {
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndPeeredIndexEntryName(indexNodeExtinction, entMeta.PartitionOrDefault(), peerName)); err != nil {
		return fmt.Errorf("failed updating missing node extinction peered index: %w", err)
	}
	return nil
}

func catalogInsertNode(tx WriteTxn, node *structs.Node) error {
	// ensure that the Partition is always non-empty within the state store
	node.Partition = acl.PartitionOrDefault(node.Partition)

	// Insert the node and update the index.
	if err := tx.Insert(tableNodes, node); err != nil {
		return fmt.Errorf("failed inserting node: %s", err)
	}

	if err := catalogUpdateNodesIndexes(tx, node.ModifyIndex, node.GetEnterpriseMeta(), node.PeerName); err != nil {
		return fmt.Errorf("failed updating nodes indexes: %w", err)
	}
	if err := catalogUpdateNodeIndexes(tx, node.ModifyIndex, node.Node, node.GetEnterpriseMeta(), node.PeerName); err != nil {
		return fmt.Errorf("failed updating node indexes: %w", err)
	}
	// Update the node's service indexes as the node information is included
	// in health queries and we would otherwise miss node updates in some cases
	// for those queries.
	if err := updateAllServiceIndexesOfNode(tx, node.ModifyIndex, node.Node, node.GetEnterpriseMeta(), node.PeerName); err != nil {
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

	if err := catalogUpdateServicesIndexes(tx, svc.ModifyIndex, &svc.EnterpriseMeta, svc.PeerName); err != nil {
		return fmt.Errorf("failed updating services indexes: %w", err)
	}

	if err := catalogUpdateServiceIndexes(tx, svc.ModifyIndex, svc.ServiceName, &svc.EnterpriseMeta, svc.PeerName); err != nil {
		return fmt.Errorf("failed updating service indexes: %w", err)
	}

	if err := catalogUpdateServiceKindIndexes(tx, svc.ModifyIndex, svc.ServiceKind, &svc.EnterpriseMeta, svc.PeerName); err != nil {
		return fmt.Errorf("failed updating service-kind indexes: %w", err)
	}

	// Update the node indexes as the service information is included in node catalog queries.
	if err := catalogUpdateNodesIndexes(tx, svc.ModifyIndex, &svc.EnterpriseMeta, svc.PeerName); err != nil {
		return fmt.Errorf("failed updating nodes indexes: %w", err)
	}
	if err := catalogUpdateNodeIndexes(tx, svc.ModifyIndex, svc.Node, &svc.EnterpriseMeta, svc.PeerName); err != nil {
		return fmt.Errorf("failed updating node indexes: %w", err)
	}

	return nil
}

func catalogNodesMaxIndex(tx ReadTxn, entMeta *acl.EnterpriseMeta, peerName string) uint64 {
	return maxIndexTxn(tx, partitionedAndPeeredIndexEntryName(tableNodes, entMeta.PartitionOrDefault(), peerName))
}

func catalogNodeMaxIndex(tx ReadTxn, nodeName string, entMeta *acl.EnterpriseMeta, peerName string) uint64 {
	return maxIndexTxn(tx, nodeIndexName(nodeName, entMeta, peerName))
}

func catalogNodeLastExtinctionIndex(tx ReadTxn, entMeta *acl.EnterpriseMeta, peerName string) uint64 {
	return maxIndexTxn(tx, partitionedAndPeeredIndexEntryName(indexNodeExtinction, entMeta.PartitionOrDefault(), peerName))
}

func catalogServicesMaxIndex(tx ReadTxn, entMeta *acl.EnterpriseMeta, peerName string) uint64 {
	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedAndPeeredIndexEntryName(tableServices, entMeta.PartitionOrDefault(), peerName))
	}
	return maxIndexTxn(tx, partitionedPeeredNamespacedIndexEntryName(tableServices, entMeta, peerName))
}

func catalogServiceMaxIndex(tx ReadTxn, serviceName string, entMeta *acl.EnterpriseMeta, peerName string) (<-chan struct{}, interface{}, error) {
	ns := entMeta.NamespaceOrDefault()
	if ns == pbnamespace.WildcardName {
		return nil, nil, fmt.Errorf("Must provide a Namespace to lookup the services index entry")
	}
	return tx.FirstWatch(tableIndex, "id", serviceIndexName(serviceName, entMeta, peerName))
}

func catalogServiceKindMaxIndex(tx ReadTxn, ws memdb.WatchSet, kind structs.ServiceKind, entMeta *acl.EnterpriseMeta, peerName string) uint64 {
	return maxIndexWatchTxn(tx, ws, serviceKindIndexName(kind, entMeta, peerName))
}

func catalogServiceListNoWildcard(tx ReadTxn, entMeta *acl.EnterpriseMeta, peerName string) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()
	if ns == pbnamespace.WildcardName {
		return nil, fmt.Errorf("Cannot list all services with the wildcard namespace")
	}

	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}

	q := Query{
		EnterpriseMeta: *entMeta,
		PeerName:       peerName,
	}
	return tx.Get(tableServices, indexID+"_prefix", q)
}

func catalogServiceListByNode(tx ReadTxn, node string, entMeta *acl.EnterpriseMeta, peerName string, allowWildcard bool) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	// TODO: accept non-pointer value for entMeta
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}

	if ns == pbnamespace.WildcardName {
		if !allowWildcard {
			return nil, fmt.Errorf("Cannot list services by node with the wildcard namespace")
		}
		return tx.Get(tableServices, indexNode, Query{Value: node, EnterpriseMeta: *entMeta, PeerName: peerName})
	} else {
		return tx.Get(tableServices, indexID+"_prefix", Query{EnterpriseMeta: *entMeta, Value: node, PeerName: peerName})
	}
}

func catalogServiceLastExtinctionIndex(tx ReadTxn, entMeta *acl.EnterpriseMeta, peerName string) (interface{}, error) {
	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return tx.First(tableIndex, "id", partitionedAndPeeredIndexEntryName(indexServiceExtinction, entMeta.PartitionOrDefault(), peerName))
	}

	return tx.First(tableIndex, "id", partitionedPeeredNamespacedIndexEntryName(indexServiceExtinction, entMeta, peerName))
}

func catalogMaxIndex(tx ReadTxn, entMeta *acl.EnterpriseMeta, peerName string, checks bool) uint64 {
	return catalogMaxIndexWatch(tx, nil, entMeta, peerName, checks)
}

func catalogMaxIndexWatch(tx ReadTxn, ws memdb.WatchSet, entMeta *acl.EnterpriseMeta, peerName string, checks bool) uint64 {
	ap := entMeta.PartitionOrDefault()
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		// Any namespace in a SINGLE partition.

		if checks {
			return maxIndexWatchTxn(tx, ws,
				partitionedAndPeeredIndexEntryName(tableNodes, ap, peerName),
				partitionedAndPeeredIndexEntryName(tableServices, ap, peerName),
				partitionedAndPeeredIndexEntryName(tableChecks, ap, peerName),
			)
		}
		return maxIndexWatchTxn(tx, ws,
			partitionedAndPeeredIndexEntryName(tableNodes, ap, peerName),
			partitionedAndPeeredIndexEntryName(tableServices, ap, peerName),
		)
	}

	// A SINGLE namespace in a SINGLE partition.

	if checks {
		return maxIndexWatchTxn(tx, ws,
			partitionedAndPeeredIndexEntryName(tableNodes, ap, peerName),
			partitionedPeeredNamespacedIndexEntryName(tableServices, entMeta, peerName),
			partitionedPeeredNamespacedIndexEntryName(tableChecks, entMeta, peerName),
		)
	}

	return maxIndexWatchTxn(tx, ws,
		partitionedAndPeeredIndexEntryName(tableNodes, ap, peerName),
		partitionedPeeredNamespacedIndexEntryName(tableServices, entMeta, peerName),
	)
}

func catalogUpdateCheckIndexes(tx WriteTxn, idx uint64, entMeta *acl.EnterpriseMeta, peerName string) error {
	// update the overall index entry for snapshot
	if err := indexUpdateMaxTxn(tx, idx, tableChecks); err != nil {
		return fmt.Errorf("failed updating index for checks table: %w", err)
	}

	// update partitioned+peered index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndPeeredIndexEntryName(tableChecks, entMeta.PartitionOrDefault(), peerName)); err != nil {
		return fmt.Errorf("failed updating partitioned+peered index for checks table: %w", err)
	}

	// update partitioned+peered+namespaced index
	if err := indexUpdateMaxTxn(tx, idx, partitionedPeeredNamespacedIndexEntryName(tableChecks, entMeta, peerName)); err != nil {
		return fmt.Errorf("failed updating partitioned+peered+namespaced index for checks table: %w", err)
	}

	return nil
}

func catalogChecksMaxIndex(tx ReadTxn, entMeta *acl.EnterpriseMeta, peerName string) uint64 {
	if entMeta.NamespaceOrDefault() == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedAndPeeredIndexEntryName(tableChecks, entMeta.PartitionOrDefault(), peerName))
	}

	return maxIndexTxn(tx, partitionedPeeredNamespacedIndexEntryName(tableChecks, entMeta, peerName))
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

	if err := catalogUpdateCheckIndexes(tx, idx, &chk.EnterpriseMeta, chk.PeerName); err != nil {
		return err
	}

	return nil
}

func validateRegisterRequestTxn(tx ReadTxn, args *structs.RegisterRequest, restore bool) (*acl.EnterpriseMeta, error) {
	args.EnterpriseMeta.Normalize()

	var (
		partitions = make(map[string]struct{})
		namespaces = make(map[string]*acl.EnterpriseMeta)
	)
	if args.Service != nil {
		args.Service.Merge(&args.EnterpriseMeta)
		args.Service.EnterpriseMeta.Normalize()

		// ensure the partition of the service being registered exists
		ap := args.Service.PartitionOrDefault()
		if err := validatePartitionExistence(tx, ap); err != nil {
			return nil, fmt.Errorf("cannot insert service into invalid partition: %v", err)
		}
		partitions[ap] = struct{}{}

		// We allow importing resources into a namespace that doesn't exist locally because namespaces are not
		// logically equivalent across clusters. The namespace is only used to help identify the imported resource.
		// Ensure the namespace of the service being registered exists.
		if args.Service.PeerName == "" {
			if err := validateNamespaceExistenceInPartition(tx, args.Service.EnterpriseMeta, restore); err != nil {
				return nil, err
			}
		}

		// ensure we don't allow registering mesh-gateway services in non-default namespaces
		ns := args.Service.NamespaceOrDefault()
		if ns != pbnamespace.DefaultName && args.Service.Kind == structs.ServiceKindMeshGateway {
			return nil, fmt.Errorf("Services with kind \"mesh-gateway\" can only be registered in the %q namespace", pbnamespace.DefaultName)
		}
		namespaces[ns] = &args.Service.EnterpriseMeta
	}

	validateCheck := func(chk *structs.HealthCheck) error {
		chk.Merge(&args.EnterpriseMeta)
		chk.EnterpriseMeta.Normalize()

		// ensure the partition of the check being registered exists
		ap := chk.PartitionOrDefault()
		if err := validatePartitionExistence(tx, ap); err != nil {
			return fmt.Errorf("cannot insert check into invalid partition: %v", err)
		}
		partitions[ap] = struct{}{}

		// We allow importing resources into a namespace that doesn't exist locally because namespaces are not
		// logically equivalent across clusters. The namespace is only used to help identify the imported resource.
		if chk.PeerName == "" {
			// Ensure the namespace of the check being registered exists
			if err := validateNamespaceExistenceInPartition(tx, chk.EnterpriseMeta, restore); err != nil {
				return err
			}
		}

		// validate that node level checks only use the default namespace
		if chk.ServiceID == "" && chk.ServiceName == "" && chk.NamespaceOrDefault() != pbnamespace.DefaultName {
			return fmt.Errorf("Node level checks cannot exist outside of the %s namespace", pbnamespace.DefaultName)
		} else if chk.ServiceID != "" || chk.ServiceName != "" {
			namespaces[chk.NamespaceOrDefault()] = &chk.EnterpriseMeta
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

	// assign first (and only) partition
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

func (s *Store) ValidateRegisterRequest(args *structs.RegisterRequest) (*acl.EnterpriseMeta, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()

	return validateRegisterRequestTxn(tx, args, false)
}

func updateKindServiceNamesIndex(tx WriteTxn, idx uint64, kind structs.ServiceKind, entMeta acl.EnterpriseMeta) error {
	if err := indexUpdateMaxTxn(tx, idx, kindServiceNameIndexName(kind.Normalized())); err != nil {
		return fmt.Errorf("failed updating %s table index: %v", tableKindServiceNames, err)
	}
	if err := indexUpdateMaxTxn(tx, idx, kindServiceNameIndexName(partitionedIndexEntryName(kind.Normalized(), entMeta.PartitionOrDefault()))); err != nil {
		return fmt.Errorf("failed updating %s partitioned index: %v", tableKindServiceNames, err)
	}
	if err := indexUpdateMaxTxn(tx, idx, kindServiceNameIndexName(partitionedAndNamespacedIndexEntryName(kind.Normalized(), &entMeta))); err != nil {
		return fmt.Errorf("failed updating %s namespaced index: %v", tableKindServiceNames, err)
	}
	return nil
}

func indexFromPeeredServiceName(psn structs.PeeredServiceName) ([]byte, error) {
	peer := structs.LocalPeerKeyword
	if psn.Peer != "" {
		// This prefix is unusual but necessary for reads which want
		// to isolate peered resources.
		// This allows you to prefix query for "peer:":
		//   partition/internal/namespace/name
		//   partition/peer:peername/namespace/name
		peer = "peer:" + psn.Peer
	}

	var b indexBuilder
	b.String(psn.ServiceName.PartitionOrDefault())
	b.String(strings.ToLower(peer))
	b.String(psn.ServiceName.NamespaceOrDefault())
	b.String(strings.ToLower(psn.ServiceName.Name))
	return b.Bytes(), nil
}
