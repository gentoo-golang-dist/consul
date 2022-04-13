//go:build consulent
// +build consulent

package auth

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/dns"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib/template"
)

func bindEnterpriseMeta(authMethod *structs.ACLAuthMethod, verifiedIdentity *authmethod.Identity) (acl.EnterpriseMeta, error) {
	var desiredMeta acl.EnterpriseMeta
	if authMethod.NamespaceOrDefault() == acl.DefaultNamespaceName {
		// In Consul >= 1.7.x, the k8s auth method could be configured to map k8s
		// namespaces to Consul namespaces when creating tokens, which would fill
		// verifiedIdentity.EnterpriseMeta.
		//
		// This was deprecated in Consul 1.8.x in favor of NamespaceRules.
		//
		// Both should only work in the default namespace. This check only affects
		// the k8s mapping though - NamespaceRules are bound below (and we validate
		// that they can only be set in the default namespace in the AuthMethodSet
		// handler).
		desiredMeta.Merge(verifiedIdentity.EnterpriseMeta)
	}

	// Fill in the rest off of the method itself.
	desiredMeta.Merge(&authMethod.EnterpriseMeta)

	// Tokens are always bound to share the same partition of their auth method
	// that created them.
	desiredMeta.Partition = authMethod.PartitionOrDefault()

	// No namespace rules to apply.
	if len(authMethod.NamespaceRules) == 0 {
		return desiredMeta, nil
	}

	// The k8s auth method did 1.7-style namespace mapping - respect it and don't
	// apply any namespace rules.
	if !authMethod.EnterpriseMeta.IsSame(&desiredMeta) {
		return desiredMeta, nil
	}

	// First matching rule wins.
	var matchingRule *structs.ACLAuthMethodNamespaceRule
	for _, rule := range authMethod.NamespaceRules {
		if doesSelectorMatch(rule.Selector, verifiedIdentity.SelectableFields) {
			matchingRule = rule
			break
		}
	}
	if matchingRule == nil {
		return desiredMeta, nil
	}

	// Compute the namespace by interpolating the identity's projected variables
	// into the rule's BindNamespace template.
	bindNamespace, valid, err := computeNamespaceRuleBindNamespace(matchingRule.BindNamespace, verifiedIdentity.ProjectedVars)
	switch {
	case err != nil:
		return acl.EnterpriseMeta{}, fmt.Errorf("cannot compute bind namespace from rule %q: %w", matchingRule.BindNamespace, err)
	case !valid:
		return acl.EnterpriseMeta{}, fmt.Errorf("computed bind namespace from rule %q is invalid: %q", matchingRule.BindNamespace, bindNamespace)
	case bindNamespace != "":
		desiredMeta.Namespace = bindNamespace
	}

	return desiredMeta, nil
}

// IsValidBindNamespace returns whether the given BindNamespace template produces
// valid results when interpolating the auth method's available variables.
func IsValidBindNamespace(bindNamespace string, availableVariables []string) (bool, error) {
	if bindNamespace == "" {
		return false, nil
	}

	fakeVarMap := make(map[string]string)
	for _, v := range availableVariables {
		fakeVarMap[v] = "fake"
	}

	_, valid, err := computeNamespaceRuleBindNamespace(bindNamespace, fakeVarMap)
	if err != nil {
		return false, err
	}
	return valid, nil
}

// computeNamespaceRuleBindNamespace processes the HIL for the provided bind
// namespace using the verified fields.
//
// - If the HIL is invalid ("", false, AN_ERROR) is returned.
// - If the computed name is not valid ("INVALID_NAME", false, nil) is returned.
// - If the computed name is valid ("VALID_NAME", true, nil) is returned.
func computeNamespaceRuleBindNamespace(bindNamespace string, projectedVars map[string]string) (string, bool, error) {
	bindNamespace, err := template.InterpolateHIL(bindNamespace, projectedVars, true)
	if err != nil {
		return "", false, err
	}

	valid := dns.IsValidLabel(bindNamespace)

	return bindNamespace, valid, nil
}
