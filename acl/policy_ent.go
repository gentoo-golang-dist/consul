//go:build consulent

package acl

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/hcl"

	"github.com/hashicorp/consul/internal/dnsutil"
	"github.com/hashicorp/consul/sentinel"
)

// must be empty or a valid DNS hostname prefix (mainly this gets rid of the restriction of ending with a '-')
var validPartialNamespaceName = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9\-]*)?$`)

// Sentinel defines a snippet of Sentinel code that can be attached to a policy.
type Sentinel struct {
	Code             string
	EnforcementLevel string
}

type EnterprisePolicyMeta struct {
	Namespace string
	Partition string
}

func (m *EnterprisePolicyMeta) NamespaceOrDefault() string {
	if m == nil || m.Namespace == "" {
		return DefaultNamespaceName
	}

	return m.Namespace
}

func (m *EnterprisePolicyMeta) PartitionOrDefault() string {
	if m == nil || m.Partition == "" {
		return DefaultPartitionName
	}

	return m.Partition
}

// EnterprisePolicy stub
type EnterpriseRule struct {
	Sentinel Sentinel `hcl:"sentinel"`
}

func (r *EnterpriseRule) Validate(policy string, conf *Config) error {
	if conf == nil {
		return nil
	}
	return isSentinelValid(conf.Sentinel, policy, r.Sentinel)
}

type EnterprisePolicyRules struct {
	Namespaces        []*NamespaceRule `hcl:"namespace,expand"`
	NamespacePrefixes []*NamespaceRule `hcl:"namespace_prefix,expand"`
	Partitions        []*PartitionRule `hcl:"partition,expand"`
	PartitionPrefixes []*PartitionRule `hcl:"partition_prefix,expand"`
}

func (r *EnterprisePolicyRules) Validate(conf *Config) error {
	for _, nsp := range r.Namespaces {
		if err := nsp.Validate(conf, false); err != nil {
			return err
		}
	}
	for _, nsp := range r.NamespacePrefixes {
		if err := nsp.Validate(conf, true); err != nil {
			return err
		}
	}
	for _, part := range r.Partitions {
		if err := part.Validate(conf, false); err != nil {
			return err
		}
	}
	for _, part := range r.PartitionPrefixes {
		if err := part.Validate(conf, true); err != nil {
			return err
		}
	}
	return nil
}

type NamespaceRule struct {
	Namespace string `hcl:",key"`

	// Access level for the namespace itself.
	Access string `hcl:"policy"`

	// This is the full rules language - we will validate that only the namespace
	// policy subset of the rules language is actually used after parsing.
	PolicyRules `hcl:",squash"`
}

func (p *NamespaceRule) Validate(conf *Config, partialNamespaceName bool) error {
	if partialNamespaceName {
		if !validPartialNamespaceName.MatchString(p.Namespace) {
			return fmt.Errorf("Invalid Namespace name prefix %q", p.Namespace)
		}
	} else {
		if !dnsutil.IsValidLabel(p.Namespace) {
			return fmt.Errorf("Invalid Namespace name %q is not a valid DNS hostname", p.Namespace)
		}
	}

	// namespace names are case insensitive and the canonical form is lowercase
	p.Namespace = strings.ToLower(p.Namespace)

	// all rules should be allowed in the default namespace - but not a ns prefix that happens
	// to start with the default name
	if !partialNamespaceName && p.Namespace == conf.GetDefaultNamespaceName() {
		return nil
	}

	// Do all the normal rule validations - this will include Sentinel policy validation
	if err := p.PolicyRules.Validate(conf); err != nil {
		return err
	}

	if len(p.PolicyRules.Agents) > 0 || len(p.PolicyRules.AgentPrefixes) > 0 {
		return fmt.Errorf("Invalid namespace acl policy: agent rules are not allowed in namespaced policies")
	}

	if len(p.PolicyRules.Events) > 0 || len(p.PolicyRules.EventPrefixes) > 0 {
		return fmt.Errorf("Invalid namespace acl policy: event rules are not allowed in namespaced policies")
	}

	if len(p.PolicyRules.PreparedQueries) > 0 || len(p.PolicyRules.PreparedQueryPrefixes) > 0 {
		return fmt.Errorf("Invalid namespace acl policy: prepared query rules are not allowed in namespaced policies")
	}

	if p.PolicyRules.Keyring != "" {
		return fmt.Errorf("Invalid namespace acl policy: keyring rules are not allowed in namespaced policies")
	}

	if p.PolicyRules.Mesh != "" {
		return fmt.Errorf("Invalid namespace acl policy: mesh rules are not allowed in namespaced policies")
	}

	if p.PolicyRules.Peering != "" {
		return fmt.Errorf("Invalid namespace acl policy: peering rules are not allowed in namespaced policies")
	}

	if p.PolicyRules.Operator != "" {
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

type PartitionRule struct {
	Partition string `hcl:",key"`

	Namespaces        []*NamespaceRule `hcl:"namespace,expand"`
	NamespacePrefixes []*NamespaceRule `hcl:"namespace_prefix,expand"`

	// This is the full rules language - we will validate that only the partition
	// policy subset of the rules language is actually used after parsing.
	PolicyRules `hcl:",squash"`
}

func (p *PartitionRule) Validate(conf *Config, partialPartitionName bool) error {
	if partialPartitionName {
		if !validPartialNamespaceName.MatchString(p.Partition) {
			return fmt.Errorf("Invalid Partition name prefix %q", p.Partition)
		}
	} else {
		if !dnsutil.IsValidLabel(p.Partition) {
			return fmt.Errorf("Invalid Partition name %q is not a valid DNS hostname", p.Partition)
		}
	}

	// partition names are case insensitive and the canonical form is lowercase
	p.Partition = strings.ToLower(p.Partition)

	// all rules should be allowed in the default partition - but not a prefix that happens
	// to start with the default name
	if !partialPartitionName && p.Partition == conf.GetDefaultPartitionName() {
		return nil
	}

	// Do all the normal rule validations - this will include Sentinel policy validation
	if err := p.PolicyRules.Validate(conf); err != nil {
		return err
	}

	// Validate any namespace sections contained within
	for _, rule := range p.Namespaces {
		if err := rule.Validate(conf, false); err != nil {
			return err
		}
	}

	for _, rule := range p.NamespacePrefixes {
		if err := rule.Validate(conf, true); err != nil {
			return err
		}
	}

	if len(p.PolicyRules.Events) > 0 || len(p.PolicyRules.EventPrefixes) > 0 {
		return fmt.Errorf("Invalid partition acl policy: event rules are not allowed in partitioned policies")
	}

	if len(p.PolicyRules.PreparedQueries) > 0 || len(p.PolicyRules.PreparedQueryPrefixes) > 0 {
		return fmt.Errorf("Invalid partition acl policy: prepared query rules are not allowed in partitioned policies")
	}

	if p.PolicyRules.Keyring != "" {
		return fmt.Errorf("Invalid partition acl policy: keyring rules are not allowed in partitioned policies")
	}

	if p.PolicyRules.Operator != "" {
		return fmt.Errorf("Invalid partition acl policy: operator rules are not allowed in partitioned policies")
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

	if p.Mesh == PolicyRead || p.Mesh == PolicyWrite {
		return true
	}

	if p.Peering == PolicyRead || p.Peering == PolicyWrite {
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

	for _, rule := range p.Identities {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
		if rule.Intentions == PolicyRead || rule.Intentions == PolicyWrite {
			return true
		}
	}

	for _, rule := range p.IdentityPrefixes {
		if rule.Policy == PolicyRead || rule.Policy == PolicyWrite {
			return true
		}
		if rule.Intentions == PolicyRead || rule.Intentions == PolicyWrite {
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

type decodeTarget struct {
	// NamespaceAccess is the "namespace policy line" used to grant
	// namespace:read, and namespace:write. It exists here for the scenario when
	// the top-level policy applies to a non-default namespace (ex:
	// structs.ACLPolicyNamespaceManagement). For namespace rules defined in an
	// hcl block, the field is NamespaceRule.Access.
	NamespaceAccess string `hcl:"policy"`

	Policy `hcl:",squash"`
}

func decodeRules(rules string, warnOnDuplicateKey bool, conf *Config, meta *EnterprisePolicyMeta) (*Policy, error) {
	target := &decodeTarget{}

	err := hcl.DecodeErrorOnDuplicates(target, rules)
	if errIsDuplicateKey(err) && warnOnDuplicateKey {
		//because the snapshot saves the unparsed rules we have to assume some snapshots exist that shouldn't fail, but
		// have duplicates
		if err := hcl.Decode(target, rules); err != nil {
			hclog.Default().Warn("Warning- Duplicate key in ACL Policy ignored", "errorMessage", err.Error())
			return nil, fmt.Errorf("Failed to parse ACL rules: %v", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("Failed to parse ACL rules: %v", err)
	}

	p := &target.Policy

	if meta.NamespaceOrDefault() != conf.GetDefaultNamespaceName() {
		// when the implicit namespace of the top-level rules is not the default namespace then we need
		// to massage things a bit to put them in a namespace rule.
		nsRule := &NamespaceRule{
			Namespace:   meta.Namespace,
			Access:      target.NamespaceAccess,
			PolicyRules: p.PolicyRules,
		}

		p.EnterprisePolicyRules.Namespaces = append(p.EnterprisePolicyRules.Namespaces, nsRule)
		// wipe out the rules at the top level
		p.PolicyRules = PolicyRules{}
	}

	if meta.NamespaceOrDefault() == conf.GetDefaultNamespaceName() {
		if target.NamespaceAccess != "" {
			return nil, fmt.Errorf("namespace policy line not allowed in default namespace")
		}
		// TODO(partitions): what if you put 'policy="write"' in a namespace_prefix?
	}

	if meta.PartitionOrDefault() != conf.GetDefaultPartitionName() {
		// when the implicit partition of the top-level rules is not the default partition then we need
		// to massage things a bit to put them in a partition rule.
		partRule := &PartitionRule{
			Partition:         meta.Partition,
			PolicyRules:       p.PolicyRules,
			Namespaces:        p.Namespaces,
			NamespacePrefixes: p.NamespacePrefixes,
		}

		p.EnterprisePolicyRules.Partitions = append(p.EnterprisePolicyRules.Partitions, partRule)
		// wipe out the rules at the top level
		p.PolicyRules = PolicyRules{}
		p.Namespaces = nil
		p.NamespacePrefixes = nil
	}

	// Walk the whole thing and validate tenancy boundaries.
	if err := validateTenancyForRule(conf, meta, p); err != nil {
		return nil, err
	}

	return p, nil
}

func errIsDuplicateKey(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "was already set. Each argument can only be defined once")
}

func validateTenancyForRule(conf *Config, meta *EnterprisePolicyMeta, p *Policy) error {
	for _, partRule := range p.EnterprisePolicyRules.Partitions {
		if err := validateTenancyForPartitionRule(conf, meta, partRule, true); err != nil {
			return err
		}
	}

	for _, partRule := range p.EnterprisePolicyRules.PartitionPrefixes {
		if err := validateTenancyForPartitionRule(conf, meta, partRule, false); err != nil {
			return err
		}
	}

	for _, nsRule := range p.EnterprisePolicyRules.Namespaces {
		if err := validateTenancyForNamespaceRule(conf, meta, nsRule, true); err != nil {
			return err
		}
	}

	for _, nsRule := range p.EnterprisePolicyRules.NamespacePrefixes {
		if err := validateTenancyForNamespaceRule(conf, meta, nsRule, false); err != nil {
			return err
		}
	}

	return nil
}

func validateTenancyForPartitionRule(conf *Config, meta *EnterprisePolicyMeta, rule *PartitionRule, exact bool) error {
	// Do similar validation to namespaces for the partition rules, and also validate the
	// namespace blocks within each partition rule.

	if meta.PartitionOrDefault() == conf.GetDefaultPartitionName() && meta.NamespaceOrDefault() == conf.GetDefaultNamespaceName() {
		return nil
	} else if !exact {
		return fmt.Errorf("Invalid policy rules: partitioned policy cannot use partition_prefix rules")
	} else if meta.PartitionOrDefault() != rule.Partition {
		return fmt.Errorf("Invalid policy rules: partitioned policy cannot define rules for other partitions")
	}

	for _, nsRule := range rule.Namespaces {
		if err := validateTenancyForNamespaceRule(conf, meta, nsRule, true); err != nil {
			return err
		}
	}

	for _, nsRule := range rule.NamespacePrefixes {
		if err := validateTenancyForNamespaceRule(conf, meta, nsRule, false); err != nil {
			return err
		}
	}

	return nil
}

func validateTenancyForNamespaceRule(conf *Config, meta *EnterprisePolicyMeta, rule *NamespaceRule, exact bool) error {
	// namespaces policies need some special treatment
	//
	// 1. namespace_prefix is not allowed
	// 2. All namespace rules must target the given namespace
	// 3. All top-level rules must be mapped to the given namespace
	//
	// For 1 & 2 in order to delegate ACL management those with acl:write privileges within a namespace
	// must not be able to create policies that would grant permissions in other namespaces (privilege escalation)
	//
	// For #3 we may eventually merge this Policy in with other policies that have come from other namespaces
	// and therefore need to put things right now by taking all those rules and synthesizing a new NamespaceRule
	//

	if meta.NamespaceOrDefault() == conf.GetDefaultNamespaceName() {
		return nil
	} else if !exact {
		return fmt.Errorf("Invalid policy rules: namespaced policy cannot use namespace_prefix rules")
	} else if meta.NamespaceOrDefault() != rule.Namespace {
		return fmt.Errorf("Invalid policy rules: namespaced policy cannot define rules for other namespaces")
	}

	return nil
}
