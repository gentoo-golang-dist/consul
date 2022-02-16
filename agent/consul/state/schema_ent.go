//go:build consulent
// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/go-memdb"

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

func partitionedAndNamespacedIndexEntryName(entry string, entMeta *structs.EnterpriseMeta) string {
	return fmt.Sprintf("partition.%s:namespace.%s:%s", entMeta.PartitionOrDefault(), entMeta.NamespaceOrDefault(), entry)
}

func partitionedIndexEntryName(entry string, partition string) string {
	return fmt.Sprintf("partition.%s:%s", partition, entry)
}
