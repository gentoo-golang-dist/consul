// +build consulent

package consul

import (
	"fmt"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-bexpr"
)

func enterpriseAuthMethodValidation(method *structs.ACLAuthMethod, validator authmethod.Validator) error {
	if len(method.NamespaceRules) == 0 {
		return nil
	}

	method.EnterpriseMeta.Normalize()
	if method.EnterpriseMeta.NamespaceOrDefault() != agentpb.NamespaceDefaultName {
		return fmt.Errorf("Invalid Auth Method: NamespaceRules are only allowed in default namespace")
	}

	blankID := validator.NewIdentity()

	for i, rule := range method.NamespaceRules {
		if rule.Selector != "" {
			_, err := bexpr.CreateEvaluatorForType(rule.Selector, nil, blankID.SelectableFields)
			if err != nil {
				return fmt.Errorf("Invalid Auth Method: invalid NamespaceRules[%d].Selector: %v", i, err)
			}
		}

		if valid, err := validateNamespaceRuleBindNamespace(rule.BindNamespace, blankID.ProjectedVarNames()); err != nil {
			return fmt.Errorf("Invalid Auth Method: invalid NamespaceRules[%d].BindNamespace: %v", i, err)
		} else if !valid {
			return fmt.Errorf("Invalid Auth Method: invalid NamespaceRules[%d].BindNamespace", i)
		}
	}

	return nil
}

func validateNamespaceRuleBindNamespace(bindNamespace string, availableFields []string) (bool, error) {
	if bindNamespace == "" {
		return false, nil
	}

	fakeVarMap := make(map[string]string)
	for _, v := range availableFields {
		fakeVarMap[v] = "fake"
	}

	_, valid, err := computeNamespaceRuleBindNamespace(bindNamespace, fakeVarMap)
	if err != nil {
		return false, err
	}
	return valid, nil
}

func computeTargetEnterpriseMeta(
	method *structs.ACLAuthMethod,
	verifiedIdentity *authmethod.Identity,
) (*structs.EnterpriseMeta, error) {
	desiredMeta := verifiedIdentity.EnterpriseMeta

	// This is the normal thing the OSS flow would use. This is what you do if
	// you AREN'T customizing it for something like NamespaceRules.
	ordinaryResult := method.TargetEnterpriseMeta(desiredMeta)

	if len(method.NamespaceRules) == 0 {
		return ordinaryResult, nil
	}

	if !method.EnterpriseMeta.IsSame(desiredMeta) {
		// If the kube integration overrides, then use that.
		return ordinaryResult, nil
	}

	// Did the auth method higher level config express a desire to change
	// anything?

	// First one that matches wins.
	var matchingRule *structs.ACLAuthMethodNamespaceRule
	for _, rule := range method.NamespaceRules {
		if doesSelectorMatch(rule.Selector, verifiedIdentity.SelectableFields) {
			matchingRule = rule
			break
		}
	}
	if matchingRule == nil {
		return ordinaryResult, nil
	}

	bindNamespace, valid, err := computeNamespaceRuleBindNamespace(matchingRule.BindNamespace, verifiedIdentity.ProjectedVars)
	if err != nil {
		return nil, fmt.Errorf("cannot compute bind namespace from rule %q: %v", matchingRule.BindNamespace, err)
	} else if !valid {
		return nil, fmt.Errorf("computed bind namespace from rule %q is invalid: %q", matchingRule.BindNamespace, bindNamespace)
	}

	if bindNamespace == "" {
		return ordinaryResult, nil
	}

	return &structs.EnterpriseMeta{Namespace: bindNamespace}, nil
}

// computeNamespaceRuleBindNamespace processes the HIL for the provided bind
// namespace using the verified fields.
//
// - If the HIL is invalid ("", false, AN_ERROR) is returned.
// - If the computed name is not valid ("INVALID_NAME", false, nil) is returned.
// - If the computed name is valid ("VALID_NAME", true, nil) is returned.
func computeNamespaceRuleBindNamespace(bindNamespace string, projectedVars map[string]string) (string, bool, error) {
	bindNamespace, err := InterpolateHIL(bindNamespace, projectedVars, true)
	if err != nil {
		return "", false, err
	}

	valid := validNamespaceName.MatchString(bindNamespace)

	return bindNamespace, valid, nil
}
