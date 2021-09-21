// +build consulent

package state

import (
	"fmt"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

const (
	indexNamespace = "namespace"
)

func addEnterpriseIndexTableACLTokens(table *memdb.TableSchema) {
	table.Indexes[indexPolicies].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromUUIDQuery),
		writeIndexMulti: multiIndexWithEnterpriseIndexable(indexPoliciesFromACLToken),
	}
	table.Indexes[indexRoles].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromUUIDQuery, validateNotWildcardNamespace),
		writeIndexMulti: multiIndexWithEnterpriseIndexable(indexRolesFromACLToken),
	}
	table.Indexes[indexLocality].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromBoolQuery),
		writeIndexMulti: indexWithWildcardNamespace(indexLocalFromACLToken),
	}

	table.Indexes[indexAuthMethod].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromAuthMethodQuery),
		writeIndexMulti: indexWithWildcardNamespace(indexAuthMethodFromACLToken),
	}

	table.Indexes[indexNamespace] = &memdb.IndexSchema{
		Name:         indexNamespace,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerMulti{
			readIndex:       indexWithEnterpriseIndexable(NilIndexer),
			writeIndexMulti: indexWithWildcardNamespace(NilIndexer),
		},
	}

	// Note: the expires-global and expires-local indexes are only used
	// internally for expired token reaping so its fine if the index doesn't
	// take the namespace into account.
}

func NilIndexer(_ interface{}) ([]byte, error) {
	return nil, nil
}

func addEnterpriseIndexTableACLPolicies(table *memdb.TableSchema) {
	table.Indexes[indexName].Indexer = indexerSingleWithPrefix{
		readIndex:   indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex:  indexWithEnterpriseIndexable(indexNameFromACLPolicy),
		prefixIndex: prefixIndexFromQuery,
	}
}

func addEnterpriseIndexTableACLRoles(table *memdb.TableSchema) {
	table.Indexes[indexName].Indexer = indexerSingleWithPrefix{
		readIndex:   indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex:  indexWithEnterpriseIndexable(indexNameFromACLRole),
		prefixIndex: prefixIndexFromQuery,
	}

	table.Indexes[indexPolicies].Indexer = indexerMulti{
		readIndex:       indexWithEnterpriseIndexable(indexFromUUIDQuery, validateNotWildcardNamespace),
		writeIndexMulti: multiIndexWithEnterpriseIndexable(multiIndexPolicyFromACLRole),
	}
}

func addEnterpriseIndexTableACLBindingRules(table *memdb.TableSchema) {
	table.Indexes[indexAuthMethod].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex: indexWithEnterpriseIndexable(indexAuthMethodFromACLBindingRule),
	}

	// This exists for aclBindingRuleList when a specific namespace is provided
	table.Indexes[indexNamespace] = &memdb.IndexSchema{
		Name:         indexNamespace,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerMulti{
			readIndex:       indexWithEnterpriseIndexable(NilIndexer),
			writeIndexMulti: indexWithWildcardNamespace(NilIndexer),
		},
	}
}

func addEnterpriseIndexTableACLAuthMethods(table *memdb.TableSchema) {
	table.Indexes[indexID].Indexer = indexerSingle{
		readIndex:  indexWithEnterpriseIndexable(indexFromQuery, validateNotWildcardNamespace),
		writeIndex: indexWithEnterpriseIndexable(indexNameFromACLAuthMethod),
	}

	table.Indexes[indexNamespace] = &memdb.IndexSchema{
		Name:         indexNamespace,
		AllowMissing: false,
		Unique:       false,
		Indexer: indexerMulti{
			readIndex:       indexWithEnterpriseIndexable(NilIndexer),
			writeIndexMulti: indexWithWildcardNamespace(NilIndexer),
		},
	}
}

///////////////////////////////////////////////////////////////////////////////
/////                     ACL Policy Functions                            /////
///////////////////////////////////////////////////////////////////////////////

func aclPolicyInsert(tx WriteTxn, policy *structs.ACLPolicy) error {
	// insert the policy into memdb
	if err := tx.Insert(tableACLPolicies, policy); err != nil {
		return fmt.Errorf("failed inserting acl policy: %v", err)
	}

	// update the overall acl-policies index
	if err := indexUpdateMaxTxn(tx, policy.ModifyIndex, tableACLPolicies); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// update the per partition acl-policies index
	if err := indexUpdateMaxTxn(tx, policy.ModifyIndex, partitionedIndexEntryName(tableACLPolicies, policy.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// udpate the per-namespace acl-policies index
	if err := indexUpdateMaxTxn(tx, policy.ModifyIndex, partitionedAndNamespacedIndexEntryName(&policy.EnterpriseMeta, tableACLPolicies)); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	return nil
}

// Some paths into here can have nil for enterprise meta, (for example see acl_endpoint.go usage of ACLBindingRuleGetByID)
func aclPolicyGetByID(tx ReadTxn, id string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch(tableACLPolicies, indexID, id)
	if err != nil {
		return nil, nil, err
	}
	if raw == nil {
		return watchCh, nil, nil
	}
	// we need to verify that the policy existed within the requested namespace
	policy := raw.(*structs.ACLPolicy)

	if entMeta == nil || (entMeta.Namespace == "" && entMeta.Partition == "") || (entMeta.Namespace == pbnamespace.WildcardName && policy.PartitionOrDefault() == entMeta.PartitionOrDefault()) {
		return watchCh, raw, nil
	}

	if policy.NamespaceOrDefault() == entMeta.NamespaceOrDefault() && policy.PartitionOrDefault() == entMeta.PartitionOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the policy doesn't exist
	return nil, nil, nil
}

func aclPolicyDeleteWithPolicy(tx WriteTxn, policy *structs.ACLPolicy, idx uint64) error {
	// remove the policy
	if err := tx.Delete(tableACLPolicies, policy); err != nil {
		return fmt.Errorf("failed deleting acl policy: %v", err)
	}

	// update the overall acl-policies index
	if err := indexUpdateMaxTxn(tx, idx, tableACLPolicies); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// update the overall acl-policies index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableACLPolicies, policy.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// update the per-namespace acl-policies index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(&policy.EnterpriseMeta, tableACLPolicies)); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}
	return nil
}

func aclPolicyMaxIndex(tx ReadTxn, policy *structs.ACLPolicy, entMeta *structs.EnterpriseMeta) uint64 {
	if policy != nil {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(&policy.EnterpriseMeta, tableACLPolicies))
	}

	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableACLPolicies, entMeta.PartitionOrDefault()))
	} else {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(entMeta, tableACLPolicies))
	}
}

func aclPolicyUpsertValidateEnterprise(tx ReadTxn, policy *structs.ACLPolicy, existing *structs.ACLPolicy) error {
	if existing != nil {
		// We don't allow changing namespaces
		if policy.EnterpriseMeta.NamespaceOrDefault() != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL policies' namespace is not permitted")
		}
	}

	return validateNamespaceExistenceInPartition(tx, policy.EnterpriseMeta, false)
}

func (s *Store) ACLPolicyUpsertValidateEnterprise(policy *structs.ACLPolicy, existing *structs.ACLPolicy) error {
	// normalize the enterprise meta
	policy.EnterpriseMeta.Normalize()

	tx := s.db.Txn(false)
	defer tx.Abort()

	return aclPolicyUpsertValidateEnterprise(tx, policy, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                        ACL Token Functions                          /////
///////////////////////////////////////////////////////////////////////////////

func aclTokenInsert(tx WriteTxn, token *structs.ACLToken) error {
	// insert the token into memdb
	if err := tx.Insert(tableACLTokens, token); err != nil {
		return fmt.Errorf("failed inserting acl token: %v", err)
	}

	// update the overall acl-tokens index
	if err := indexUpdateMaxTxn(tx, token.ModifyIndex, tableACLTokens); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}

	// update the per-partition acl-tokens index
	if err := indexUpdateMaxTxn(tx, token.ModifyIndex, partitionedIndexEntryName(tableACLTokens, token.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}

	// udpate the per-namespace acl-tokens index
	if err := indexUpdateMaxTxn(tx, token.ModifyIndex, partitionedAndNamespacedIndexEntryName(token.EnterpriseMetadata(), tableACLTokens)); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}

	return nil
}

func aclTokenGetFromIndex(tx ReadTxn, id string, index string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch(tableACLTokens, index, id)
	if err != nil {
		return nil, nil, err
	}

	if raw == nil {
		return watchCh, nil, nil
	}

	// we need to verify that the token existed within the requested namespace
	token := raw.(*structs.ACLToken)

	if entMeta == nil || (entMeta.Namespace == "" && entMeta.Partition == "") || (entMeta.Namespace == pbnamespace.WildcardName && token.PartitionOrDefault() == entMeta.PartitionOrDefault()) {
		return watchCh, raw, nil
	}

	if token.NamespaceOrDefault() == entMeta.NamespaceOrDefault() && token.PartitionOrDefault() == entMeta.PartitionOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the policy doesn't exist
	return nil, nil, nil
}

func aclTokenListAll(tx ReadTxn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	return tx.Get(tableACLTokens, indexNamespace, entMeta)
}

func aclTokenListByPolicy(tx ReadTxn, policy string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	// TODO: accept non-pointer value
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		// this just doesn't make sense as policies must be in the same namespace as the token.
		// so get the policy and then make the token list request with the namespace of that policy
		return nil, fmt.Errorf("Cannot list tokens by linked policy with the wildcard namespace specifier")
	}

	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	// TODO: accept non-pointer value
	q := Query{
		Value:          policy,
		EnterpriseMeta: *entMeta,
	}
	return tx.Get(tableACLTokens, indexPolicies, q)
}

func aclTokenListByRole(tx ReadTxn, role string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	// TODO: accept non-pointer value
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		// this just doesn't make sense as roles must be in the same namespace as the token.
		// so get the role and then make the token list request with the namespace of that role
		return nil, fmt.Errorf("Cannot list tokens by linked role with the wildcard namespace specifier")
	}
	// TODO: accept non-pointer value
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	return tx.Get(tableACLTokens, indexRoles, Query{Value: role, EnterpriseMeta: *entMeta})
}

func aclTokenListByAuthMethod(tx ReadTxn, authMethod string, authMethodMeta, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	methodNS := authMethodMeta.NamespaceOrDefault()

	if methodNS == pbnamespace.WildcardName {
		// An auth method is uniquely identified within a namespace. We do not allow wildcard ops where things my
		// happen to have the same name but really are distinct unrelated resources. Note that we do allow the
		// tokens namespace to be wildcarded because an auth method in the default namespace can create tokens
		// in other namespaces.
		return nil, fmt.Errorf("Cannot list tokens by auth method with the wildcard namespace specifier")
	}
	// TODO: accept non-pointer value
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	if authMethodMeta == nil {
		authMethodMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}

	return tx.Get(tableACLTokens, indexAuthMethod, AuthMethodQuery{Value: authMethod, EnterpriseMeta: *entMeta, AuthMethodEntMeta: *authMethodMeta})
}

func aclTokenDeleteWithToken(tx WriteTxn, token *structs.ACLToken, idx uint64) error {
	// remove the token
	if err := tx.Delete(tableACLTokens, token); err != nil {
		return fmt.Errorf("failed deleting acl token: %v", err)
	}

	// update the overall acl-tokens index
	if err := indexUpdateMaxTxn(tx, idx, tableACLTokens); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}

	// update the partitioned acl-tokens index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableACLTokens, token.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}

	// update the partitioned acl-tokens index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableACLTokens, token.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}

	// update the per-namespace acl-tokens index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(token.EnterpriseMetadata(), tableACLTokens)); err != nil {
		return fmt.Errorf("failed updating acl tokens index: %v", err)
	}
	return nil
}

func aclTokenMaxIndex(tx ReadTxn, token *structs.ACLToken, entMeta *structs.EnterpriseMeta) uint64 {
	if token != nil {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(token.EnterpriseMetadata(), tableACLTokens))
	}
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableACLTokens, entMeta.PartitionOrDefault()))
	}
	return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(entMeta, tableACLTokens))
}

func aclTokenUpsertValidateEnterprise(tx WriteTxn, token *structs.ACLToken, existing *structs.ACLToken) error {
	if existing != nil {
		// We don't allow changing namespaces
		if token.EnterpriseMeta.NamespaceOrDefault() != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL token's namespace is not permitted")
		}
		if token.EnterpriseMeta.PartitionOrDefault() != existing.EnterpriseMeta.PartitionOrDefault() {
			return fmt.Errorf("Changing an ACL token's partition is not permitted")
		}
	}

	return validateNamespaceExistenceInPartition(tx, token.EnterpriseMeta, false)
}

func (s *Store) ACLTokenUpsertValidateEnterprise(token *structs.ACLToken, existing *structs.ACLToken) error {
	// default the namespace
	token.EnterpriseMeta.Normalize()

	tx := s.db.Txn(false)
	defer tx.Abort()

	return aclTokenUpsertValidateEnterprise(tx, token, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                         ACL Role Functions                          /////
///////////////////////////////////////////////////////////////////////////////

func aclRoleInsert(tx WriteTxn, role *structs.ACLRole) error {
	// insert the role into memdb
	if err := tx.Insert(tableACLRoles, role); err != nil {
		return fmt.Errorf("failed inserting acl role: %v", err)
	}

	// update the overall acl-roles index
	if err := indexUpdateMaxTxn(tx, role.ModifyIndex, tableACLRoles); err != nil {
		return fmt.Errorf("failed updating acl roles index: %v", err)
	}

	// update the per partition acl-roles index
	if err := indexUpdateMaxTxn(tx, role.ModifyIndex, partitionedIndexEntryName(tableACLRoles, role.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl roles index: %v", err)
	}

	// udpate the per-namespace acl-roles index
	if err := indexUpdateMaxTxn(tx, role.ModifyIndex, partitionedAndNamespacedIndexEntryName(&role.EnterpriseMeta, tableACLRoles)); err != nil {
		return fmt.Errorf("failed updating acl roles index: %v", err)
	}

	return nil
}

func aclRoleGetByID(tx ReadTxn, id string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch(tableACLRoles, indexID, id)
	if err != nil {
		return nil, nil, err
	}

	if raw == nil {
		return watchCh, nil, nil
	}

	// we need to verify that the role existed within the requested namespace
	role := raw.(*structs.ACLRole)

	if entMeta == nil || (entMeta.Namespace == "" && entMeta.Partition == "") || (entMeta.Namespace == pbnamespace.WildcardName && role.PartitionOrDefault() == entMeta.PartitionOrDefault()) {
		return watchCh, raw, nil
	}

	if role.NamespaceOrDefault() == entMeta.NamespaceOrDefault() && role.PartitionOrDefault() == entMeta.PartitionOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the role doesn't exist
	return nil, nil, nil
}

func aclRoleDeleteWithRole(tx WriteTxn, role *structs.ACLRole, idx uint64) error {
	// remove the role
	if err := tx.Delete(tableACLRoles, role); err != nil {
		return fmt.Errorf("failed deleting acl role: %v", err)
	}

	// update the overall acl-roles index
	if err := indexUpdateMaxTxn(tx, idx, tableACLRoles); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// update the per partition acl-roles index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableACLRoles, role.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}

	// update the per-namespace acl-roles index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(&role.EnterpriseMeta, tableACLRoles)); err != nil {
		return fmt.Errorf("failed updating acl policies index: %v", err)
	}
	return nil
}

func aclRoleMaxIndex(tx ReadTxn, role *structs.ACLRole, entMeta *structs.EnterpriseMeta) uint64 {
	if role != nil {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(&role.EnterpriseMeta, tableACLRoles))
	}

	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableACLRoles, entMeta.PartitionOrDefault()))
	} else {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(entMeta, tableACLRoles))
	}
}

func aclRoleUpsertValidateEnterprise(tx ReadTxn, role *structs.ACLRole, existing *structs.ACLRole) error {
	if existing != nil {
		// We don't allow changing namespaces
		if role.EnterpriseMeta.NamespaceOrDefault() != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL role's namespace is not permitted")
		}
	}

	return validateNamespaceExistenceInPartition(tx, role.EnterpriseMeta, false)
}

func (s *Store) ACLRoleUpsertValidateEnterprise(role *structs.ACLRole, existing *structs.ACLRole) error {
	role.EnterpriseMeta.Normalize()

	tx := s.db.Txn(false)
	defer tx.Abort()

	return aclRoleUpsertValidateEnterprise(tx, role, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                     ACL Binding Rule Functions                      /////
///////////////////////////////////////////////////////////////////////////////

func aclBindingRuleInsert(tx WriteTxn, rule *structs.ACLBindingRule) error {
	rule.EnterpriseMeta.Normalize()
	// insert the role into memdb
	if err := tx.Insert(tableACLBindingRules, rule); err != nil {
		return fmt.Errorf("failed inserting acl role: %v", err)
	}

	// update the overall acl-binding-rules index
	if err := indexUpdateMaxTxn(tx, rule.ModifyIndex, tableACLBindingRules); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}

	// update the per partition acl-binding-rules index
	if err := indexUpdateMaxTxn(tx, rule.ModifyIndex, partitionedIndexEntryName(tableACLBindingRules, rule.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}

	// update the per-namespace acl-binding-rules index
	if err := indexUpdateMaxTxn(tx, rule.ModifyIndex, partitionedAndNamespacedIndexEntryName(&rule.EnterpriseMeta, tableACLBindingRules)); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}

	return nil
}

func aclBindingRuleGetByID(tx ReadTxn, id string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	watchCh, raw, err := tx.FirstWatch(tableACLBindingRules, indexID, id)
	if err != nil {
		return nil, nil, err
	}

	if raw == nil {
		return watchCh, nil, nil
	}
	// we need to verify that the rule existed within the requested namespace
	rule := raw.(*structs.ACLBindingRule)

	if entMeta == nil || (entMeta.Namespace == "" && entMeta.Partition == "") ||
		(entMeta.Namespace == pbnamespace.WildcardName &&
			rule.PartitionOrDefault() == entMeta.PartitionOrDefault()) {
		return watchCh, raw, nil
	}

	// The *OrDefault might be unnecessary here because of the tests for "" above
	if rule.Namespace == entMeta.NamespaceOrDefault() && rule.Partition == entMeta.PartitionOrDefault() {
		return watchCh, raw, nil
	}

	// no match so make it look like the role doesn't exist
	return nil, nil, nil
}

func aclBindingRuleList(tx ReadTxn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	return tx.Get(tableACLBindingRules, indexNamespace, entMeta)
}

func aclBindingRuleListByAuthMethod(tx ReadTxn, method string, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		// this just doesn't make sense as auth methods must be in the same namespace as the rule.
		// so get the method and then make the rule list request with the namespace of that policy
		return nil, fmt.Errorf("Cannot list binding rules by linked auth method with the wildcard namespace specifier")
	}

	// TODO: replace with helper
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	query := Query{
		Value:          method,
		EnterpriseMeta: *entMeta,
	}

	return tx.Get(tableACLBindingRules, indexAuthMethod, query)
}

func aclBindingRuleDeleteWithRule(tx WriteTxn, rule *structs.ACLBindingRule, idx uint64) error {
	// remove the rule
	if err := tx.Delete(tableACLBindingRules, rule); err != nil {
		return fmt.Errorf("failed deleting acl binding rule: %v", err)
	}

	// update the overall acl-binding-rules index
	if err := indexUpdateMaxTxn(tx, idx, tableACLBindingRules); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}

	// update the per partition acl-binding-rules index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableACLBindingRules, rule.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}

	// update the per-namespace acl-binding-rules index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(&rule.EnterpriseMeta, tableACLBindingRules)); err != nil {
		return fmt.Errorf("failed updating acl binding rules index: %v", err)
	}
	return nil
}

func aclBindingRuleMaxIndex(tx ReadTxn, rule *structs.ACLBindingRule, entMeta *structs.EnterpriseMeta) uint64 {
	if rule != nil {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(&rule.EnterpriseMeta, tableACLBindingRules))
	}
	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableACLBindingRules, entMeta.PartitionOrDefault()))
	} else {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(entMeta, tableACLBindingRules))
	}
}

func aclBindingRuleUpsertValidateEnterprise(tx ReadTxn, rule *structs.ACLBindingRule, existing *structs.ACLBindingRule) error {
	ns := rule.EnterpriseMeta.NamespaceOrDefault()

	if existing != nil {
		// We don't allow changing namespaces
		if ns != existing.EnterpriseMeta.NamespaceOrDefault() {
			return fmt.Errorf("Changing an ACL binding rule's namespace is not permitted")
		}
	}

	if ns != pbnamespace.DefaultName && rule.BindType == structs.BindingRuleBindTypeNode {
		return fmt.Errorf("Only binding rules in the %q namespace may using Node Identities", pbnamespace.DefaultName)
	}

	return validateNamespaceExistenceInPartition(tx, rule.EnterpriseMeta, false)
}

func (s *Store) ACLBindingRuleUpsertValidateEnterprise(rule *structs.ACLBindingRule, existing *structs.ACLBindingRule) error {
	rule.EnterpriseMeta.Normalize()

	tx := s.db.Txn(false)
	defer tx.Abort()

	return aclBindingRuleUpsertValidateEnterprise(tx, rule, existing)
}

///////////////////////////////////////////////////////////////////////////////
/////                     ACL Auth Method Functions                       /////
///////////////////////////////////////////////////////////////////////////////
func aclAuthMethodInsert(tx WriteTxn, method *structs.ACLAuthMethod) error {
	// insert the auth method into memdb
	if err := tx.Insert(tableACLAuthMethods, method); err != nil {
		return fmt.Errorf("failed inserting acl role: %v", err)
	}

	// update the overall acl-auth-methods index
	if err := indexUpdateMaxTxn(tx, method.ModifyIndex, tableACLAuthMethods); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}

	// update the per partition acl-auth-methods index
	if err := indexUpdateMaxTxn(tx, method.ModifyIndex, partitionedIndexEntryName(tableACLAuthMethods, method.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}

	// update the per-namespace acl-auth-methods index
	if err := indexUpdateMaxTxn(tx, method.ModifyIndex, partitionedAndNamespacedIndexEntryName(&method.EnterpriseMeta, tableACLAuthMethods)); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}

	return nil
}

func aclAuthMethodGetByName(tx ReadTxn, method string, entMeta *structs.EnterpriseMeta) (<-chan struct{}, interface{}, error) {
	if entMeta == nil {
		entMeta = structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	return tx.FirstWatch(tableACLAuthMethods, indexID, Query{Value: method, EnterpriseMeta: *entMeta})
}

func aclAuthMethodList(tx ReadTxn, entMeta *structs.EnterpriseMeta) (memdb.ResultIterator, error) {
	return tx.Get(tableACLAuthMethods, indexNamespace, entMeta)
}

func aclAuthMethodDeleteWithMethod(tx WriteTxn, method *structs.ACLAuthMethod, idx uint64) error {
	// remove the method
	if err := tx.Delete(tableACLAuthMethods, method); err != nil {
		return fmt.Errorf("failed deleting acl auth method: %v", err)
	}

	// update the overall acl-auth-methods index
	if err := indexUpdateMaxTxn(tx, idx, tableACLAuthMethods); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}

	// update the per partition acl-auth-methods index
	if err := indexUpdateMaxTxn(tx, idx, partitionedIndexEntryName(tableACLAuthMethods, method.EnterpriseMeta.PartitionOrDefault())); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}

	// update the per-namespace acl-auth-methods index
	if err := indexUpdateMaxTxn(tx, idx, partitionedAndNamespacedIndexEntryName(&method.EnterpriseMeta, tableACLAuthMethods)); err != nil {
		return fmt.Errorf("failed updating acl auth methods index: %v", err)
	}
	return nil
}

func aclAuthMethodMaxIndex(tx ReadTxn, method *structs.ACLAuthMethod, entMeta *structs.EnterpriseMeta) uint64 {
	if method != nil {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(&method.EnterpriseMeta, tableACLAuthMethods))
	}

	ns := entMeta.NamespaceOrDefault()

	if ns == pbnamespace.WildcardName {
		return maxIndexTxn(tx, partitionedIndexEntryName(tableACLAuthMethods, entMeta.PartitionOrDefault()))
	} else {
		return maxIndexTxn(tx, partitionedAndNamespacedIndexEntryName(entMeta, tableACLAuthMethods))
	}
}

func aclAuthMethodUpsertValidateEnterprise(tx ReadTxn, method *structs.ACLAuthMethod, _ *structs.ACLAuthMethod) error {
	// since auth methods have no ids its impossible to attempt to change their namespace
	// instead it would be just creating a new one.
	return validateNamespaceExistenceInPartition(tx, method.EnterpriseMeta, false)
}

func (s *Store) ACLAuthMethodUpsertValidateEnterprise(method *structs.ACLAuthMethod, existing *structs.ACLAuthMethod) error {
	method.EnterpriseMeta.Normalize()

	tx := s.db.Txn(false)
	defer tx.Abort()

	return aclAuthMethodUpsertValidateEnterprise(tx, method, existing)
}

func indexAuthMethodFromACLToken(raw interface{}) ([]byte, error) {
	p, ok := raw.(*structs.ACLToken)
	if !ok {
		return nil, fmt.Errorf("unexpected type %T for structs.ACLToken index", raw)
	}

	if p.AuthMethod == "" {
		return nil, errMissingValueForIndex
	}

	var b indexBuilder
	b.String(strings.ToLower(p.AuthMethod))

	b.String(strings.ToLower(p.ACLAuthMethodEnterpriseMeta.ToEnterpriseMeta().NamespaceOrDefault()))

	return b.Bytes(), nil
}
