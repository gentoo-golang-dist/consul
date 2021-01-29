// +build consulent

package state

import "github.com/hashicorp/go-memdb"

func withEnterpriseSchema(schema *memdb.DBSchema) {
	for _, table := range schema.Tables {
		switch table.Name {
		case tableServices:
			addEnterpriseIndexTableServices(table)
		case tableChecks:
			addEnterpriseIndexTableChecks(table)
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
