// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
)

///////////////////////////////////////////////////////////////////////////////
/////                          ACL Table Schemas                          /////
///////////////////////////////////////////////////////////////////////////////

func tokensTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "acl-tokens",
		Indexes: map[string]*memdb.IndexSchema{
			// Accessor IDs are unique across all namespaces so the extra namespace indexing is unneeded
			"accessor": &memdb.IndexSchema{
				Name: "accessor",
				// DEPRECATED (ACL-Legacy-Compat) - we should not AllowMissing here once legacy compat is removed
				AllowMissing: true,
				Unique:       true,
				Indexer: &memdb.UUIDFieldIndex{
					Field: "AccessorID",
				},
			},
			// Secret IDs are unique across all namespaces so the extra namespace indexing is unneeded
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.StringFieldIndex{
					Field:     "SecretID",
					Lowercase: false,
				},
			},
			"policies": &memdb.IndexSchema{
				Name: "policies",
				// Need to allow missing for the anonymous token
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundMultiIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&TokenPoliciesIndex{},
					},
				},
			},
			"roles": &memdb.IndexSchema{
				Name:         "roles",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundMultiIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&TokenRolesIndex{},
					},
				},
			},
			"authmethod": &memdb.IndexSchema{
				Name:         "authmethod",
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundMultiIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "AuthMethod",
							Lowercase: false,
						},
					},
				},
			},
			"local": &memdb.IndexSchema{
				Name:         "local",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.CompoundMultiIndex{
					Indexes: []memdb.Indexer{
						&NamespaceMultiIndex{},
						&memdb.ConditionalIndex{
							Conditional: func(obj interface{}) (bool, error) {
								if token, ok := obj.(*structs.ACLToken); ok {
									return token.Local, nil
								}
								return false, nil
							},
						},
					},
				},
			},
			"namespace": &memdb.IndexSchema{
				Name:         "namespace",
				AllowMissing: false,
				Unique:       false,
				Indexer:      &NamespaceIndex{},
			},
			// Note: this index is only ever used internally for expired token
			// reaping so its fine if the index doesn't take the namespace into account
			"expires-global": {
				Name:         "expires-global",
				AllowMissing: true,
				Unique:       false,
				Indexer:      &TokenExpirationIndex{LocalFilter: false},
			},
			// Note: this index is only ever used internally for expired token
			// reaping so its fine if the index doesn't take the namespace into account
			"expires-local": {
				Name:         "expires-local",
				AllowMissing: true,
				Unique:       false,
				Indexer:      &TokenExpirationIndex{LocalFilter: true},
			},

			//DEPRECATED (ACL-Legacy-Compat) - This index is only needed while we support upgrading v1 to v2 acls
			// This table indexes all the ACL tokens that do not have an AccessorID
			// Note: this index is only ever used internally for by the leader to assign accessors to
			// legacy tokens so its fine if the index doesn't take the namespace into account
			"needs-upgrade": &memdb.IndexSchema{
				Name:         "needs-upgrade",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.ConditionalIndex{
					Conditional: func(obj interface{}) (bool, error) {
						if token, ok := obj.(*structs.ACLToken); ok {
							return token.AccessorID == "", nil
						}
						return false, nil
					},
				},
			},
		},
	}
}

func policiesTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "acl-policies",
		Indexes: map[string]*memdb.IndexSchema{
			// This index does not need to be namespace aware as we will enforce that all
			// policy ids are unique across namespaces
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.UUIDFieldIndex{
					Field: "ID",
				},
			},
			"name": &memdb.IndexSchema{
				Name:         "name",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Name",
							Lowercase: true,
						},
					},
				},
			},
		},
	}
}

func rolesTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "acl-roles",
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.UUIDFieldIndex{
					Field: "ID",
				},
			},
			"name": &memdb.IndexSchema{
				Name:         "name",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Name",
							Lowercase: true,
						},
					},
				},
			},
			"policies": &memdb.IndexSchema{
				Name: "policies",
				// Need to allow missing for the anonymous token
				AllowMissing: true,
				Unique:       false,
				Indexer: &memdb.CompoundMultiIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&RolePoliciesIndex{},
					},
				},
			},
		},
	}
}

func bindingRulesTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "acl-binding-rules",
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.UUIDFieldIndex{
					Field: "ID",
				},
			},
			"authmethod": &memdb.IndexSchema{
				Name:         "authmethod",
				AllowMissing: false,
				Unique:       false,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "AuthMethod",
							Lowercase: true,
						},
					},
				},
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

func authMethodsTableSchema() *memdb.TableSchema {
	return &memdb.TableSchema{
		Name: "acl-auth-methods",
		Indexes: map[string]*memdb.IndexSchema{
			"id": &memdb.IndexSchema{
				Name:         "id",
				AllowMissing: false,
				Unique:       true,
				Indexer: &memdb.CompoundIndex{
					Indexes: []memdb.Indexer{
						&NamespaceIndex{},
						&memdb.StringFieldIndex{
							Field:     "Name",
							Lowercase: true,
						},
					},
				},
			},
		},
	}
}

///////////////////////////////////////////////////////////////////////////////
/////                        ACL Policy Functions                         /////
///////////////////////////////////////////////////////////////////////////////

func policyNamespaceIndexName(ns string) string {
	return fmt.Sprintf("acl-policies.%s", ns)
}

func (s *Store) aclPolicyInsert(tx *memdb.Txn, policy *structs.ACLPolicy, updateIndexes bool) error {
	// insert the policy into memdb
	if err := tx.Insert("acl-policies", policy); err != nil {
		return fmt.Errorf("failed inserting acl policy: %v", err)
	}

	if updateIndexes {
		// update the overall acl-policies index
		if err := tx.Insert("index", &IndexEntry{"acl-policies", policy.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl policies index: %v", err)
		}

		// udpate the per-namespace acl-policies index
		if err := tx.Insert("index", &IndexEntry{policyNamespaceIndexName(policy.NamespaceOrDefault()), policy.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl policies index: %v", err)
		}
	}

	return nil
}

func (s *Store) aclPolicyGetByID(tx *memdb.Txn, id string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch("acl-policies", "id", id)
	if err != nil {
		return nil, nil, err
	}

	if entMeta == nil {
		return watchCh, raw, nil
	}

	if raw == nil {
		return watchCh, nil, nil
	}

	// we need to verify that the policy existed within the requested namespace
	policy := raw.(*structs.ACLPolicy)

	if policy.NamespaceOrDefault() == entMeta.NamespaceOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the policy doesn't exist
	return nil, nil, nil
}

func (s *Store) aclPolicyGetByName(tx *memdb.Txn, name string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	// no need to manually check the namespace as the index itself takes care of it
	return tx.FirstWatch("acl-policies", "name", entMeta.NamespaceOrDefault(), name)
}

func (s *Store) aclPolicyList(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// iterate through all policies in all namespaces
		return tx.Get("acl-policies", "id")
	} else {
		return tx.Get("acl-policies", "name_prefix", ns)
	}
}

func (s *Store) aclPolicyDeleteWithPolicy(tx *memdb.Txn, policy *structs.ACLPolicy, idx uint64) error {
	// remove the policy
	if err := tx.Delete("acl-policies", policy); err != nil {
		return fmt.Errorf("failed deleting acl policy: %v", err)
	}

	// update the overall acl-policies index
	if err := tx.Insert("index", &IndexEntry{"acl-policies", idx}); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// update the per-namespace acl-policies index
	if err := tx.Insert("index", &IndexEntry{policyNamespaceIndexName(policy.EnterpriseMeta.NamespaceOrDefault()), idx}); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}
	return nil
}

func (s *Store) aclPolicyMaxIndex(tx *memdb.Txn, policy *structs.ACLPolicy, entMeta *structs.EnterpriseMeta) uint64 {
	if policy != nil {
		return maxIndexTxn(tx, policyNamespaceIndexName(policy.NamespaceOrDefault()))
	}

	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "acl-policies")
	} else {
		return maxIndexTxn(tx, policyNamespaceIndexName(ns))
	}
}

func (s *Store) aclPolicyUpsertValidateEnterprise(tx *memdb.Txn, policy *structs.ACLPolicy, existing *structs.ACLPolicy) error {
	if existing != nil {
		// We don't allow changing namespaces
		if policy.EnterpriseMeta.NamespaceOrDefault() != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL policies' namespace is not permitted")
		}
	}

	ns := policy.EnterpriseMeta.NamespaceOrDefault()
	if agentpb.NamespaceDefaultName == ns {
		return nil
	}
	return s.validateNamespaceExistence(tx, policy.EnterpriseMeta.NamespaceOrDefault())
}

func (s *Store) ACLPolicyUpsertValidateEnterprise(policy *structs.ACLPolicy, existing *structs.ACLPolicy) error {
	// default the namespace
	if policy.EnterpriseMeta.Namespace == "" {
		policy.EnterpriseMeta.Namespace = agentpb.NamespaceDefaultName
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.aclPolicyUpsertValidateEnterprise(tx, policy, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                        ACL Token Functions                          /////
///////////////////////////////////////////////////////////////////////////////

func tokenNamespaceIndexName(ns string) string {
	return fmt.Sprintf("acl-tokens.%s", ns)
}

func (s *Store) aclTokenInsert(tx *memdb.Txn, token *structs.ACLToken, updateIndexes bool) error {
	// insert the token into memdb
	if err := tx.Insert("acl-tokens", token); err != nil {
		return fmt.Errorf("failed inserting acl token: %v", err)
	}

	if updateIndexes {
		// update the overall acl-tokens index
		if err := tx.Insert("index", &IndexEntry{"acl-tokens", token.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl tokens index: %v", err)
		}

		// udpate the per-namespace acl-tokens index
		if err := tx.Insert("index", &IndexEntry{tokenNamespaceIndexName(token.NamespaceOrDefault()), token.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl tokens index: %v", err)
		}
	}

	return nil
}

func (s *Store) aclTokenGetFromIndex(tx *memdb.Txn, id string, index string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch("acl-tokens", index, id)
	if err != nil {
		return nil, nil, err
	}

	if entMeta == nil {
		return watchCh, raw, nil
	}

	if raw == nil {
		return watchCh, nil, nil
	}

	// we need to verify that the token existed within the requested namespace
	token := raw.(*structs.ACLToken)

	if token.NamespaceOrDefault() == entMeta.NamespaceOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the policy doesn't exist
	return nil, nil, nil
}

func (s *Store) aclTokenListAll(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// iterate through all policies in all namespaces
		return tx.Get("acl-tokens", "id")
	} else {
		return tx.Get("acl-tokens", "namespace", ns)
	}
}

func (s *Store) aclTokenListLocal(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	// if the namespace is the wildcard that will also be handled as the local index uses
	// the NamespaceMultiIndex instead of the NamespaceIndex
	return tx.Get("acl-tokens", "local", entMeta.NamespaceOrDefault(), true)
}

func (s *Store) aclTokenListGlobal(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	// if the namespace is the wildcard that will also be handled as the local index uses
	// the NamespaceMultiIndex instead of the NamespaceIndex
	return tx.Get("acl-tokens", "local", entMeta.NamespaceOrDefault(), false)
}

func (s *Store) aclTokenListByPolicy(tx *memdb.Txn, policy string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// this just doesn't make sense as policies must be in the same namespace as the token.
		// so get the policy and then make the token list request with the namespace of that policy
		return nil, fmt.Errorf("Cannot list tokens by linked policy with the wildcard namespace specifier")
	}

	return tx.Get("acl-tokens", "policies", ns, policy)
}

func (s *Store) aclTokenListByRole(tx *memdb.Txn, role string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// this just doesn't make sense as roles must be in the same namespace as the token.
		// so get the role and then make the token list request with the namespace of that role
		return nil, fmt.Errorf("Cannot list tokens by linked role with the wildcard namespace specifier")
	}
	return tx.Get("acl-tokens", "roles", entMeta.NamespaceOrDefault(), role)
}

func (s *Store) aclTokenListByAuthMethod(tx *memdb.Txn, authMethod string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// this just doesn't make sense as auth method must be in the same namespace as the token.
		// so get the auth method and then make the token list request with the namespace of that auth method
		return nil, fmt.Errorf("Cannot list tokens by auth method with the wildcard namespace specifier")
	}
	return tx.Get("acl-tokens", "authmethod", entMeta.NamespaceOrDefault(), authMethod)
}

func (s *Store) aclTokenDeleteWithToken(tx *memdb.Txn, token *structs.ACLToken, idx uint64) error {
	// remove the token
	if err := tx.Delete("acl-tokens", token); err != nil {
		return fmt.Errorf("failed deleting acl token: %v", err)
	}

	// update the overall acl-tokens index
	if err := tx.Insert("index", &IndexEntry{"acl-tokens", idx}); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}

	// update the per-namespace acl-tokens index
	if err := tx.Insert("index", &IndexEntry{tokenNamespaceIndexName(token.EnterpriseMeta.NamespaceOrDefault()), idx}); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}
	return nil
}

func (s *Store) aclTokenMaxIndex(tx *memdb.Txn, token *structs.ACLToken, entMeta *structs.EnterpriseMeta) uint64 {
	if token != nil {
		return maxIndexTxn(tx, tokenNamespaceIndexName(token.NamespaceOrDefault()))
	}
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "acl-tokens")
	} else {
		return maxIndexTxn(tx, tokenNamespaceIndexName(ns))
	}
}

func (s *Store) aclTokenUpsertValidateEnterprise(tx *memdb.Txn, token *structs.ACLToken, existing *structs.ACLToken) error {
	if existing != nil {
		// We don't allow changing namespaces
		if token.EnterpriseMeta.NamespaceOrDefault() != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL token's namespace is not permitted")
		}
	}

	ns := token.EnterpriseMeta.NamespaceOrDefault()
	if agentpb.NamespaceDefaultName == ns {
		return nil
	}
	return s.validateNamespaceExistence(tx, token.EnterpriseMeta.NamespaceOrDefault())
}

func (s *Store) ACLTokenUpsertValidateEnterprise(token *structs.ACLToken, existing *structs.ACLToken) error {
	// default the namespace
	if token.EnterpriseMeta.Namespace == "" {
		token.EnterpriseMeta.Namespace = agentpb.NamespaceDefaultName
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.aclTokenUpsertValidateEnterprise(tx, token, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                         ACL Role Functions                          /////
///////////////////////////////////////////////////////////////////////////////

func roleNamespaceIndexName(ns string) string {
	return fmt.Sprintf("acl-roles.%s", ns)
}

func (s *Store) aclRoleInsert(tx *memdb.Txn, role *structs.ACLRole, updateIndexes bool) error {
	// insert the role into memdb
	if err := tx.Insert("acl-roles", role); err != nil {
		return fmt.Errorf("failed inserting acl role: %v", err)
	}

	if updateIndexes {
		// update the overall acl-roles index
		if err := tx.Insert("index", &IndexEntry{"acl-roles", role.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl roles index: %v", err)
		}

		// udpate the per-namespace acl-roles index
		if err := tx.Insert("index", &IndexEntry{roleNamespaceIndexName(role.NamespaceOrDefault()), role.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl roles index: %v", err)
		}
	}

	return nil
}

func (s *Store) aclRoleGetByID(tx *memdb.Txn, id string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch("acl-roles", "id", id)
	if err != nil {
		return nil, nil, err
	}

	if entMeta == nil {
		return watchCh, raw, nil
	}

	if raw == nil {
		return watchCh, nil, nil
	}

	// we need to verify that the role existed within the requested namespace
	role := raw.(*structs.ACLRole)

	if role.NamespaceOrDefault() == entMeta.NamespaceOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the role doesn't exist
	return nil, nil, nil
}

func (s *Store) aclRoleGetByName(tx *memdb.Txn, name string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	// no need to manually check the namespace as the index will take care of it.
	return tx.FirstWatch("acl-roles", "name", entMeta.NamespaceOrDefault(), name)
}

func (s *Store) aclRoleList(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// iterate through all policies in all namespaces
		return tx.Get("acl-roles", "id")
	} else {
		return tx.Get("acl-roles", "name_prefix", ns)
	}
}

func (s *Store) aclRoleListByPolicy(tx *memdb.Txn, policy string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// this just doesn't make sense as policies must be in the same namespace as the role.
		// so get the policy and then make the role list request with the namespace of that policy
		return nil, fmt.Errorf("Cannot list roles by linked policy with the wildcard namespace specifier")
	}
	// if the namespace is the wildcard that will also be handled as the policies index uses
	// the NamespaceMultiIndex instead of the NamespaceIndex
	return tx.Get("acl-roles", "policies", entMeta.NamespaceOrDefault(), policy)
}

func (s *Store) aclRoleDeleteWithRole(tx *memdb.Txn, role *structs.ACLRole, idx uint64) error {
	// remove the role
	if err := tx.Delete("acl-roles", role); err != nil {
		return fmt.Errorf("failed deleting acl role: %v", err)
	}

	// update the overall acl-roles index
	if err := tx.Insert("index", &IndexEntry{"acl-roles", idx}); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// update the per-namespace acl-roles index
	if err := tx.Insert("index", &IndexEntry{roleNamespaceIndexName(role.EnterpriseMeta.NamespaceOrDefault()), idx}); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}
	return nil
}

func (s *Store) aclRoleMaxIndex(tx *memdb.Txn, role *structs.ACLRole, entMeta *structs.EnterpriseMeta) uint64 {
	if role != nil {
		return maxIndexTxn(tx, roleNamespaceIndexName(role.NamespaceOrDefault()))
	}

	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "acl-roles")
	} else {
		return maxIndexTxn(tx, roleNamespaceIndexName(ns))
	}
}

func (s *Store) aclRoleUpsertValidateEnterprise(tx *memdb.Txn, role *structs.ACLRole, existing *structs.ACLRole) error {
	if existing != nil {
		// We don't allow changing namespaces
		if role.EnterpriseMeta.NamespaceOrDefault() != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL role's namespace is not permitted")
		}
	}

	ns := role.EnterpriseMeta.NamespaceOrDefault()
	if agentpb.NamespaceDefaultName == ns {
		return nil
	}
	return s.validateNamespaceExistence(tx, ns)
}

func (s *Store) ACLRoleUpsertValidateEnterprise(role *structs.ACLRole, existing *structs.ACLRole) error {
	// default the namespace
	if role.EnterpriseMeta.Namespace == "" {
		role.EnterpriseMeta.Namespace = agentpb.NamespaceDefaultName
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.aclRoleUpsertValidateEnterprise(tx, role, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                     ACL Binding Rule Functions                      /////
///////////////////////////////////////////////////////////////////////////////

func bindingRuleNamespaceIndexName(ns string) string {
	return fmt.Sprintf("acl-binding-rules.%s", ns)
}

func (s *Store) aclBindingRuleInsert(tx *memdb.Txn, rule *structs.ACLBindingRule, updateIndexes bool) error {
	// insert the role into memdb
	if err := tx.Insert("acl-binding-rules", rule); err != nil {
		return fmt.Errorf("failed inserting acl role: %v", err)
	}

	if updateIndexes {
		// update the overall acl-binding-rules index
		if err := tx.Insert("index", &IndexEntry{"acl-binding-rules", rule.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl binding rules index: %v", err)
		}

		// udpate the per-namespace acl-binding-rules index
		if err := tx.Insert("index", &IndexEntry{bindingRuleNamespaceIndexName(rule.NamespaceOrDefault()), rule.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl binding rules index: %v", err)
		}
	}

	return nil
}

func (s *Store) aclBindingRuleGetByID(tx *memdb.Txn, id string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch("acl-binding-rules", "id", id)
	if err != nil {
		return nil, nil, err
	}

	if entMeta == nil {
		return watchCh, raw, nil
	}

	if raw == nil {
		return watchCh, nil, nil
	}

	// we need to verify that the role existed within the requested namespace
	role := raw.(*structs.ACLBindingRule)

	if role.Namespace == entMeta.NamespaceOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the role doesn't exist
	return nil, nil, nil
}

func (s *Store) aclBindingRuleList(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// iterate through all binding rules in all namespaces
		return tx.Get("acl-binding-rules", "id")
	} else {
		return tx.Get("acl-binding-rules", "namespace", ns)
	}
}

func (s *Store) aclBindingRuleListByAuthMethod(tx *memdb.Txn, method string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// this just doesn't make sense as auth methods must be in the same namespace as the rule.
		// so get the method and then make the rule list request with the namespace of that policy
		return nil, fmt.Errorf("Cannot list binding rules by linked auth method with the wildcard namespace specifier")
	}

	return tx.Get("acl-binding-rules", "authmethod", entMeta.NamespaceOrDefault(), method)
}

func (s *Store) aclBindingRuleDeleteWithRule(tx *memdb.Txn, rule *structs.ACLBindingRule, idx uint64) error {
	// remove the rule
	if err := tx.Delete("acl-binding-rules", rule); err != nil {
		return fmt.Errorf("failed deleting acl binding rule: %v", err)
	}

	// update the overall acl-binding-rules index
	if err := tx.Insert("index", &IndexEntry{"acl-binding-rules", idx}); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}

	// update the per-namespace acl-binding-rules index
	if err := tx.Insert("index", &IndexEntry{bindingRuleNamespaceIndexName(rule.EnterpriseMeta.NamespaceOrDefault()), idx}); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}
	return nil
}

func (s *Store) aclBindingRuleMaxIndex(tx *memdb.Txn, rule *structs.ACLBindingRule, entMeta *structs.EnterpriseMeta) uint64 {
	if rule != nil {
		return maxIndexTxn(tx, bindingRuleNamespaceIndexName(rule.NamespaceOrDefault()))
	}
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "acl-binding-rules")
	} else {
		return maxIndexTxn(tx, bindingRuleNamespaceIndexName(ns))
	}
}

func (s *Store) aclBindingRuleUpsertValidateEnterprise(tx *memdb.Txn, rule *structs.ACLBindingRule, existing *structs.ACLBindingRule) error {
	if existing != nil {
		// We don't allow changing namespaces
		if rule.EnterpriseMeta.NamespaceOrDefault() != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL binding rule's namespace is not permitted")
		}
	}

	ns := rule.EnterpriseMeta.NamespaceOrDefault()
	if agentpb.NamespaceDefaultName == ns {
		return nil
	}
	return s.validateNamespaceExistence(tx, ns)
}

func (s *Store) ACLBindingRuleUpsertValidateEnterprise(rule *structs.ACLBindingRule, existing *structs.ACLBindingRule) error {
	// default the namespace
	if rule.EnterpriseMeta.Namespace == "" {
		rule.EnterpriseMeta.Namespace = agentpb.NamespaceDefaultName
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.aclBindingRuleUpsertValidateEnterprise(tx, rule, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                     ACL Auth Method Functions                       /////
///////////////////////////////////////////////////////////////////////////////

func authMethodNamespaceIndexName(ns string) string {
	return fmt.Sprintf("acl-auth-methods.%s", ns)
}

func (s *Store) aclAuthMethodInsert(tx *memdb.Txn, method *structs.ACLAuthMethod, updateIndexes bool) error {
	// insert the auth method into memdb
	if err := tx.Insert("acl-auth-methods", method); err != nil {
		return fmt.Errorf("failed inserting acl role: %v", err)
	}

	if updateIndexes {
		// update the overall acl-auth-methods index
		if err := tx.Insert("index", &IndexEntry{"acl-auth-methods", method.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl auth methods index: %v", err)
		}

		// udpate the per-namespace acl-auth-methods index
		if err := tx.Insert("index", &IndexEntry{authMethodNamespaceIndexName(method.NamespaceOrDefault()), method.ModifyIndex}); err != nil {
			return fmt.Errorf("failed updating acl auth methods index: %v", err)
		}
	}

	return nil
}

func (s *Store) aclAuthMethodGetByName(tx *memdb.Txn, method string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	return tx.FirstWatch("acl-auth-methods", "id", entMeta.NamespaceOrDefault(), method)
}

func (s *Store) aclAuthMethodList(tx *memdb.Txn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		// iterate through all auth methods in all namespaces
		return tx.Get("acl-auth-methods", "id")
	} else {
		return tx.Get("acl-auth-methods", "id_prefix", ns)
	}
}

func (s *Store) aclAuthMethodDeleteWithMethod(tx *memdb.Txn, method *structs.ACLAuthMethod, idx uint64) error {
	// remove the method
	if err := tx.Delete("acl-auth-methods", method); err != nil {
		return fmt.Errorf("failed deleting acl auth method: %v", err)
	}

	// update the overall acl-auth-methods index
	if err := tx.Insert("index", &IndexEntry{"acl-auth-methods", idx}); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}

	// update the per-namespace acl-auth-methods index
	if err := tx.Insert("index", &IndexEntry{authMethodNamespaceIndexName(method.EnterpriseMeta.NamespaceOrDefault()), idx}); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}
	return nil
}

func (s *Store) aclAuthMethodMaxIndex(tx *memdb.Txn, method *structs.ACLAuthMethod, entMeta *structs.EnterpriseMeta) uint64 {
	if method != nil {
		return maxIndexTxn(tx, authMethodNamespaceIndexName(method.NamespaceOrDefault()))
	}

	ns := entMeta.NamespaceOrDefault()

	if ns == agentpb.NamespaceWildcardName {
		return maxIndexTxn(tx, "acl-auth-methods")
	} else {
		return maxIndexTxn(tx, authMethodNamespaceIndexName(ns))
	}
}

func (s *Store) aclAuthMethodUpsertValidateEnterprise(tx *memdb.Txn, method *structs.ACLAuthMethod, _ *structs.ACLAuthMethod) error {
	// since auth methods have no ids its impossible to attempt to change their namespace
	// instead it would be just creating a new one.

	ns := method.EnterpriseMeta.NamespaceOrDefault()
	if agentpb.NamespaceDefaultName == ns {
		return nil
	}
	return s.validateNamespaceExistence(tx, ns)
}

func (s *Store) ACLAuthMethodUpsertValidateEnterprise(method *structs.ACLAuthMethod, existing *structs.ACLAuthMethod) error {
	// default the namespace
	if method.EnterpriseMeta.Namespace == "" {
		method.EnterpriseMeta.Namespace = agentpb.NamespaceDefaultName
	}

	tx := s.db.Txn(false)
	defer tx.Abort()

	return s.aclAuthMethodUpsertValidateEnterprise(tx, method, existing)
}
