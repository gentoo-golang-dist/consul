// +build consulent

package acl

import (
	"fmt"

	"github.com/hashicorp/consul/sentinel"
)

// Sentinel defines a snippet of Sentinel code that can be attached to a policy.
type Sentinel struct {
	Code             string
	EnforcementLevel string
}

// EnterprisePolicy stub
type EnterpriseRule struct {
	Sentinel Sentinel `hcl:"sentinel"`
}

func (r *EnterpriseRule) Validate(policy string, conf *EnterpriseACLConfig) error {
	if conf == nil {
		return nil
	}
	return isSentinelValid(conf.Sentinel, policy, r.Sentinel)
}

type EnterprisePolicyRules struct {
	Namespaces        []*NamespaceRule `hcl:"namespace,expand"`
	NamespacePrefixes []*NamespaceRule `hcl:"namespace_prefix,expand"`
}

func (r *EnterprisePolicyRules) Validate(conf *EnterpriseACLConfig) error {
	for _, nsp := range r.Namespaces {
		if err := nsp.Validate(conf); err != nil {
			return err
		}
	}
	for _, nsp := range r.NamespacePrefixes {
		if err := nsp.Validate(conf); err != nil {
			return err
		}
	}
	return nil
}

type NamespaceRule struct {
	Namespace string `hcl:",key"`

	// This is the full rules language - we will validate that only the namespace
	// policy subset of the rules language is actually used after parsing.
	PolicyRules `hcl:",squash"`
}

func (p *NamespaceRule) Validate(conf *EnterpriseACLConfig) error {
	// Do all the normal rule validations - this will include Sentinel policy validation
	if err := p.PolicyRules.Validate(conf); err != nil {
		return err
	}

	if len(p.PolicyRules.Agents) > 0 || len(p.PolicyRules.AgentPrefixes) > 0 {
		// TODO (namespaces) Better error maybe?
		return fmt.Errorf("Invalid namespace acl policy: agent rules are not allowed in namespaced policies")
	}

	if len(p.PolicyRules.Events) > 0 || len(p.PolicyRules.EventPrefixes) > 0 {
		// TODO (namespaces) Better error maybe?
		return fmt.Errorf("Invalid namespace acl policy: event rules are not allowed in namespaced policies")
	}

	if len(p.PolicyRules.PreparedQueries) > 0 || len(p.PolicyRules.PreparedQueryPrefixes) > 0 {
		// TODO (namespaces) Better error maybe?
		return fmt.Errorf("Invalid namespace acl policy: prepared query rules are not allowed in namespaced policies")
	}

	if p.PolicyRules.Keyring != "" {
		// TODO (namespaces) Better error maybe?
		return fmt.Errorf("Invalid namespace acl policy: keyring rules are not allowed in namespaced policies")
	}

	if p.PolicyRules.Operator != "" {
		// TODO (namespaces) Better error maybe?
		return fmt.Errorf("Invalid namespace acl policy: operator rules are not allowed in namespaced policies")
	}

	for _, nr := range p.PolicyRules.Nodes {
		if nr.Policy == PolicyWrite {
			return fmt.Errorf("Invalid namespace acl policy: namespace policies may not grant write privileges to nodes")
		}
	}

	for _, nr := range p.PolicyRules.NodePrefixes {
		if nr.Policy == PolicyWrite {
			return fmt.Errorf("Invalid namespace acl policy: namespace policies may not grant write privileges to nodes")
		}
	}

	return nil
}

// isSentinelValid makes sure the given sentinel block is valid, and will skip
// out if the evaluator is nil.
func isSentinelValid(sentinel sentinel.Evaluator, basicPolicy string, sp Sentinel) error {
	// Sentinel not enabled at all, or for this policy.
	if sentinel == nil {
		return nil
	}
	if sp.Code == "" {
		return nil
	}

	access, err := AccessLevelFromString(basicPolicy)
	if err != nil {
		return err
	}
	// We only allow sentinel code on write policies at this time.
	if access != AccessWrite {
		return fmt.Errorf("code is only allowed for write policies")
	}

	// Validate the sentinel parts.
	switch sp.EnforcementLevel {
	case "", "soft-mandatory", "hard-mandatory":
		// OK
	default:
		return fmt.Errorf("unsupported enforcement level %q", sp.EnforcementLevel)
	}
	return sentinel.Compile(sp.Code)
}

func (p *PolicyRules) anyReadAccess() bool {
	if p.ACL == PolicyRead || p.ACL == PolicyWrite {
		return true
	}

	if p.Keyring == PolicyRead || p.Keyring == PolicyWrite {
		return true
	}

	if p.Operator == PolicyRead || p.Operator == PolicyWrite {
		return true
	}

	for _, rule := range p.Agents {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.AgentPrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.Keys {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite || rule.Policy == PolicyList {
			return true
		}
	}

	for _, rule := range p.KeyPrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite || rule.Policy == PolicyList {
			return true
		}
	}

	for _, rule := range p.Nodes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.NodePrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.Services {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}

		if rule.Intentions == PolicyRead || rule.Intentions == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.ServicePrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
		if rule.Intentions == PolicyRead || rule.Intentions == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.Sessions {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.SessionPrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.Events {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.EventPrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.PreparedQueries {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.PreparedQueryPrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
	}

	return false
}
