//go:build consulent
// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func withEnterpriseSchema(db *memdb.DBSchema) {
	addTableSchemas(db,
		areasTableSchema,
		namespaceDeletionsTableSchema,
		namespaceTableSchema,
		partitionTableSchema,
	)

	for _, table := range db.Tables {
		switch table.Name {
		case tableNodes:
			addEnterpriseIndexTableNodes(table)
		case tableServices:
			addEnterpriseIndexTableServices(table)
		case tableChecks:
			addEnterpriseIndexTableChecks(table)
		case tableGatewayServices:
			addEnterpriseIndexTableGatewayServices(table)
		case tableMeshTopology:
			addEnterpriseIndexTableMeshTopology(table)
		case tableServiceVirtualIPs:
			addEnterpriseIndexTableServiceVirtualIPs(table)
		case tableKindServiceNames:
			addEnterpriseIndexTableKindServiceNames(table)
		case tableCoordinates:
			addEnterpriseIndexTableCoordinates(table)
		case tableACLTokens:
			addEnterpriseIndexTableACLTokens(table)
		case tableACLPolicies:
			addEnterpriseIndexTableACLPolicies(table)
		case tableACLRoles:
			addEnterpriseIndexTableACLRoles(table)
		case tableACLBindingRules:
			addEnterpriseIndexTableACLBindingRules(table)
		case tableACLAuthMethods:
			addEnterpriseIndexTableACLAuthMethods(table)
		case tableConfigEntries:
			addEnterpriseIndexTableConfigEntries(table)
		}

	}
}

// Deprecated: likely you want partitionedAndNamespacedIndexEntryName
func namespacedIndexEntryName(namespace string, entry string) string {
	return fmt.Sprintf("namespace.%s:%s", namespace, entry)
}

// partitionedAndNamespacedIndexEntryName should be used for tenanted entities.
// NOTE: Checks, Services, and Nodes are peered and must be keyed by peer as well.
// Refer to partitionedAndPeeredIndexEntryName and partitionedPeeredNamespacedIndexEntryName.
func partitionedAndNamespacedIndexEntryName(entry string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf("partition.%s:namespace.%s:%s", entMeta.PartitionOrDefault(), entMeta.NamespaceOrDefault(), entry)
}

func partitionedIndexEntryName(entry string, partition string) string {
	return fmt.Sprintf("partition.%s:%s", partition, entry)
}

// partitionedAndPeeredIndexEntryName returns the partitioned and peered index key
// for an importable entity (e.g. checks, services, or nodes).
func partitionedAndPeeredIndexEntryName(entry, partition, peerName string) string {
	if peerName == "" {
		peerName = structs.LocalPeerKeyword
	}
	return fmt.Sprintf("partition.%s:peer.%s:%s", partition, peerName, entry)
}

// partitionedPeeredNamespacedIndexEntryName returns the partitioned, peered, and
// namespaced index key for an importable entity (e.g. checks, services, or nodes)
//
// Note: Namespace has different semantics if an entry is peered.
// If peered, namespace refers to the remote namespace belonging to the peer.
// If not peered, namespace refers to the local namespace in the partition.
func partitionedPeeredNamespacedIndexEntryName(entry string, entMeta *acl.EnterpriseMeta, peerName string) string {
	if peerName == "" {
		peerName = structs.LocalPeerKeyword
	}
	return fmt.Sprintf("partition.%s:peer.%s:namespace.%s:%s",
		entMeta.PartitionOrDefault(), peerName, entMeta.NamespaceOrDefault(), entry)
}
