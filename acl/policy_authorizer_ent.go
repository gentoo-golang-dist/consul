//go:build consulent

package acl

import (
	"fmt"

	"github.com/armon/go-radix"

	"github.com/hashicorp/consul/sentinel"
)

// DefaultPolicyEnforcementLevel will be used if the user leaves the level
// blank when configuring an ACL.
const DefaultPolicyEnforcementLevel = "hard-mandatory"

type enterprisePolicyAuthorizer struct {
	sentinel sentinel.Evaluator
}

func (authz *enterprisePolicyAuthorizer) init(conf *Config) {
	if conf != nil {
		authz.sentinel = conf.Sentinel
	}
}

func (authz *enterprisePolicyAuthorizer) enforce(rule *EnterpriseRule, entCtx *AuthorizerContext) EnforcementDecision {
	var scopeFn sentinel.ScopeFn
	if entCtx != nil {
		scopeFn = entCtx.Scope
	}
	return authz.executeCodePolicy(rule, scopeFn)
}

func (authz *enterprisePolicyAuthorizer) executeCodePolicy(rule *EnterpriseRule, scope sentinel.ScopeFn) EnforcementDecision {
	// no sentinel evaluator - default
	if authz.sentinel == nil {
		return Default
	}

	// No enterprise specific rule - default (this should never happen as enforce should have been
	// called with the address of a non-pointer field in a structure)
	if rule == nil {
		return Default
	}

	policy := rule.Sentinel

	// no sentinel policy - allow
	if policy.Code == "" || scope == nil {
		return Default
	}

	enforcement := policy.EnforcementLevel
	if enforcement == "" {
		enforcement = DefaultPolicyEnforcementLevel
	}

	if authz.sentinel.Execute(policy.Code, enforcement, scope()) {
		return Allow
	}

	return Deny
}

func (p *policyAuthorizer) NamespaceRead(string, *AuthorizerContext) EnforcementDecision {
	if p.operatorRule == nil {
		return Default
	}
	// This should never be hit but just in case we want to enforce operator:read access which
	// would be slightly more strict than allowing operator:read OR any read access within the namespace
	return enforce(p.operatorRule.access, AccessRead)
}

func (p *policyAuthorizer) NamespaceWrite(string, *AuthorizerContext) EnforcementDecision {
	if p.operatorRule == nil {
		return Default
	}
	return enforce(p.operatorRule.access, AccessWrite)
}

type namespaceAuthorizer struct {
	// defaultNamespace to use when the AuthorizerContext hasn't set the Namespace field
	config *Config
	// namespaces is a tree of namespaceAuthorizerRadixLeaf used to look up a
	// namespace by prefix or exact name match.
	namespaces *radix.Tree
}

// namespaceAuthorizerRadixLeaf is used as the leaf in the radix.Tree to store
// Authorizers scoped to a namespace within the namespaceAuthorizer.
type namespaceAuthorizerRadixLeaf struct {
	// access level for the namespace itself.
	access AccessLevel

	exact        *policyAuthorizer
	exactNSRead  bool
	prefix       *policyAuthorizer
	prefixNSRead bool
}

func newNamespaceAuthorizer(policy *Policy, entConfig *Config) (*namespaceAuthorizer, error) {
	authz := &namespaceAuthorizer{
		config:     entConfig,
		namespaces: radix.New(),
	}

	defaultInserted := false
	for _, nsRule := range policy.EnterprisePolicyRules.Namespaces {
		var rules *PolicyRules
		if nsRule.Namespace == entConfig.GetDefaultNamespaceName() {
			// need to merge these rules with the un-namespaced rules
			var ctx policyRulesMergeContext
			ctx.init()
			ctx.merge(&nsRule.PolicyRules)
			ctx.merge(&policy.PolicyRules)

			var finalRules PolicyRules
			ctx.fill(&finalRules)

			rules = &finalRules
			defaultInserted = true
		} else {
			rules = &nsRule.PolicyRules
		}

		nsAuthz, err := newPolicyAuthorizerFromRules(rules, entConfig)
		if err != nil {
			return nil, err
		}

		leaf := authz.getLeaf(nsRule.Namespace)
		leaf.exact = nsAuthz
		leaf.exactNSRead = rules.anyReadAccess()
		if nsRule.Access != "" {
			leaf.access, err = AccessLevelFromString(nsRule.Access)
			if err != nil {
				return nil, fmt.Errorf("namespace %v: %w", nsRule.Namespace, err)
			}
		}
	}

	if !defaultInserted {
		nsAuthz, err := newPolicyAuthorizerFromRules(&policy.PolicyRules, entConfig)
		if err != nil {
			return nil, err
		}

		leaf := authz.getLeaf(entConfig.GetDefaultNamespaceName())
		leaf.exact = nsAuthz
		leaf.exactNSRead = policy.PolicyRules.anyReadAccess()
	}

	for _, nsRule := range policy.EnterprisePolicyRules.NamespacePrefixes {
		nsAuthz, err := newPolicyAuthorizerFromRules(&nsRule.PolicyRules, entConfig)
		if err != nil {
			return nil, err
		}

		leaf := authz.getLeaf(nsRule.Namespace)
		leaf.prefix = nsAuthz
		leaf.prefixNSRead = nsRule.PolicyRules.anyReadAccess()
		if nsRule.Access != "" {
			leaf.access, err = AccessLevelFromString(nsRule.Access)
			if err != nil {
				return nil, fmt.Errorf("namespace prefix %v: %w", nsRule.Namespace, err)
			}
		}
	}

	return authz, nil
}

func (n *namespaceAuthorizer) targetNamespace(ctx *AuthorizerContext) string {
	if ctx != nil && ctx.Namespace != "" {
		return ctx.Namespace
	}
	return n.config.GetDefaultNamespaceName()
}

func (n *namespaceAuthorizer) getAuthorizersForNamespace(ns string) (exact *policyAuthorizer, prefix *policyAuthorizer) {
	n.namespaces.WalkPath(ns, func(path string, leaf interface{}) bool {
		authorizers := leaf.(*namespaceAuthorizerRadixLeaf)
		if authorizers.exact != nil && path == ns {
			exact = authorizers.exact
		}
		if authorizers.prefix != nil {
			prefix = authorizers.prefix
		}
		return false
	})
	return
}

// getLeaf from a namespace nameOrPrefix. If the leaf does not yet exist, it will
// be created and inserted before being returned.
func (n *namespaceAuthorizer) getLeaf(nameOrPrefix string) *namespaceAuthorizerRadixLeaf {
	leaf, found := n.namespaces.Get(nameOrPrefix)
	if found {
		return leaf.(*namespaceAuthorizerRadixLeaf)
	}

	nsLeaf := &namespaceAuthorizerRadixLeaf{}
	n.namespaces.Insert(nameOrPrefix, nsLeaf)
	return nsLeaf
}

// NewPolicyAuthorizer merges the policies and returns an Authorizer that will enforce them
func NewPolicyAuthorizer(policies []*Policy, entConfig *Config) (Authorizer, error) {
	return newPartitionAuthorizer(policies, entConfig)
}

// NewPolicyAuthorizerWithDefaults will actually created a ChainedAuthorizer with
// the policies compiled into one Authorizer and the backup policy of the defaultAuthz
func NewPolicyAuthorizerWithDefaults(defaultAuthz Authorizer, policies []*Policy, entConfig *Config) (Authorizer, error) {
	authz, err := newPartitionAuthorizer(policies, entConfig)
	if err != nil {
		return nil, err
	}

	return NewChainedAuthorizer([]Authorizer{authz, defaultAuthz}), nil
}

func (n *namespaceAuthorizer) anyAllowed(auth func(*policyAuthorizer) EnforcementDecision) EnforcementDecision {
	return anyAllowed(n.namespaces, func(raw interface{}, prefixOnly bool) EnforcementDecision {
		leaf := raw.(*namespaceAuthorizerRadixLeaf)
		decision := Default

		if leaf.prefix != nil {
			decision = auth(leaf.prefix)
		}

		if prefixOnly || decision == Allow || leaf.exact == nil {
			return decision
		}

		return auth(leaf.exact)
	})
}

func (n *namespaceAuthorizer) allAllowed(auth func(*policyAuthorizer) EnforcementDecision) EnforcementDecision {
	return allAllowed(n.namespaces, func(raw interface{}, prefixOnly bool) EnforcementDecision {
		leaf := raw.(*namespaceAuthorizerRadixLeaf)
		prefixDecision := Default

		if leaf.prefix != nil {
			prefixDecision = auth(leaf.prefix)
		}

		if prefixOnly || prefixDecision == Deny || leaf.exact == nil {
			return prefixDecision
		}

		decision := auth(leaf.exact)

		if decision == Default {
			// basically this means defer to the prefix decision
			// as the authorizer made no decision with an exact
			// match rule.
			return prefixDecision
		}

		return decision
	})
}

// ACLRead checks for permission to list all the ACLs
func (n *namespaceAuthorizer) ACLRead(ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	// When a wildcard NS is requested we check if any of the per-NS authorizers would grant ACLRead
	// If none do we return Default. The exception to this is if there is a namespace_prefix "" rule
	// that denies access. In that case when no other rule exists to grant access we will Deny it
	// instead of returning Default. In default-deny cases this should be pretty much the same
	// thing but if you are using default-allow then there is a difference.
	if ns == n.config.GetWildcardNamespaceName() {
		return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.ACLRead(ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ACLRead(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ACLRead(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// ACLWrite checks for permission to manipulate ACLs
func (n *namespaceAuthorizer) ACLWrite(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ACLWrite(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ACLWrite(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// AgentRead checks for permission to read from agent endpoints for a
// given node.
func (n *namespaceAuthorizer) AgentRead(node string, ctx *AuthorizerContext) EnforcementDecision {
	// agent rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.AgentRead(node, ctx)
	}
	return Default
}

// AgentWrite checks for permission to make changes via agent endpoints
// for a given node.
func (n *namespaceAuthorizer) AgentWrite(node string, ctx *AuthorizerContext) EnforcementDecision {
	// agent rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.AgentWrite(node, ctx)
	}
	return Default
}

// EventRead determines if a specific event can be queried.
func (n *namespaceAuthorizer) EventRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	// event rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.EventRead(name, ctx)
	}
	return Default
}

// EventWrite determines if a specific event may be fired.
func (n *namespaceAuthorizer) EventWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	// event rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.EventWrite(name, ctx)
	}
	return Default
}

// IdentityRead checks for permission to read a given workload identity.
func (n *namespaceAuthorizer) IdentityRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityRead(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityRead(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IdentityReadAllInAnyNamespace will check whether all workload identities can be read in
// any namespace of this partition or partition_prefix authorizer.
//
// We will return Allow upon encountering a namespace or namespace_prefix rule containing
// `identity_prefix "" { policy = "<read | write>" }`.
func (n *namespaceAuthorizer) IdentityReadAllInAnyNamespace(ctx *AuthorizerContext) EnforcementDecision {
	return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
		return authz.IdentityReadAll(ctx)
	})
}

// IdentityReadAll checks for permission to read all workload identities.
func (n *namespaceAuthorizer) IdentityReadAll(ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.allAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.IdentityReadAll(ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityReadAll(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityReadAll(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IdentityWrite checks for permission to create or update a given
// workload identity.
func (n *namespaceAuthorizer) IdentityWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityWrite(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityWrite(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IdentityWriteAny checks for write permission on any workload identity.
func (n *namespaceAuthorizer) IdentityWriteAny(ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.IdentityWriteAny(ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityWriteAny(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityWriteAny(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IntentionDefaultAllow determines the default authorized behavior
// when no intentions match a Connect request.
func (n *namespaceAuthorizer) IntentionDefaultAllow(ctx *AuthorizerContext) EnforcementDecision {
	// this only makes sense to defer to some default root policy
	return Default
}

// IntentionRead determines if a specific intention can be read.
func (n *namespaceAuthorizer) IntentionRead(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.IntentionRead(prefix, ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.IntentionRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IntentionRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IntentionWrite determines if a specific intention can be
// created, modified, or deleted.
func (n *namespaceAuthorizer) IntentionWrite(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.allAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.IntentionWrite(prefix, ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.IntentionWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IntentionWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyList checks for permission to list keys under a prefix
func (n *namespaceAuthorizer) KeyList(keyPrefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyList(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyList(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyRead checks for permission to read a given key
func (n *namespaceAuthorizer) KeyRead(key string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyRead(key, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyRead(key, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyWrite checks for permission to write a given key
func (n *namespaceAuthorizer) KeyWrite(key string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyWrite(key, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyWrite(key, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyWritePrefix checks for permission to write to an
// entire key prefix. This means there must be no sub-policies
// that deny a write.
func (n *namespaceAuthorizer) KeyWritePrefix(keyPrefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyWritePrefix(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyWritePrefix(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyringRead determines if the encryption keyring used in
// the gossip layer can be read.
func (n *namespaceAuthorizer) KeyringRead(ctx *AuthorizerContext) EnforcementDecision {
	// keyring rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.KeyringRead(ctx)
	}
	return Default
}

// KeyringWrite determines if the keyring can be manipulated
func (n *namespaceAuthorizer) KeyringWrite(ctx *AuthorizerContext) EnforcementDecision {
	// keyring rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.KeyringWrite(ctx)
	}
	return Default
}

// NodeRead checks for permission to read (discover) a given node.
func (n *namespaceAuthorizer) NodeRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	// When a wildcard NS is requested we check if any of the per-NS authorizers would grant NodeRead
	// If none do we return Default. The exception to this is if there is a namespace_prefix "" rule
	// that denies access. In that case when no other rule exists to grant access we will Deny it
	// instead of returning Default. In default-deny cases this should be pretty much the same
	// thing but if you are using default-allow then there is a difference.
	if ns == n.config.GetWildcardNamespaceName() {
		return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.NodeRead(name, ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.NodeRead(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.NodeRead(name, ctx); decision != Default {
			return decision
		}
	}

	return Default
}

// NodeReadAllInAnyNamespace will check whether all nodes can be read in any namespace of
// this partition or partition_prefix authorizer.
//
// We will return Allow upon encountering a namespace or namespace_prefix rule containing
// `node_prefix "" { policy = "<read | write>" }`.
func (n *namespaceAuthorizer) NodeReadAllInAnyNamespace(ctx *AuthorizerContext) EnforcementDecision {
	return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
		return authz.NodeReadAll(ctx)
	})
}

func (n *namespaceAuthorizer) NodeReadAll(ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.allAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.NodeReadAll(ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.NodeReadAll(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.NodeReadAll(ctx); decision != Default {
			return decision
		}
	}

	return Default
}

// NodeWrite checks for permission to create or update (register) given node.
func (n *namespaceAuthorizer) NodeWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	// NodeWrite can only be granted in the default namespace but we allow other namespaces to be set in the
	// ctx because its likely that the same ctx could also be used for validating access to write to a service

	// check only the default namespace (no prefix match) for node write. node:write cannot be granted to
	// a namespace prefix rule.
	exactAuthz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if exactAuthz != nil {
		return exactAuthz.NodeWrite(name, ctx)
	}
	return Default
}

// MeshRead determines if the read-only Consul mesh functions can be used.
func (n *namespaceAuthorizer) MeshRead(ctx *AuthorizerContext) EnforcementDecision {
	// Mesh rules are only allowed in the default namespace.
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.MeshRead(ctx)
	}
	// Default to OperatorRead access.
	return authz.OperatorRead(ctx)
}

// MeshWrite determines if the state-changing Consul mesh functions can be used.
func (n *namespaceAuthorizer) MeshWrite(ctx *AuthorizerContext) EnforcementDecision {
	// Mesh rules are only allowed in the default namespace.
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.MeshWrite(ctx)
	}

	// Default to OperatorWrite access.
	return authz.OperatorWrite(ctx)
}

// PeeringRead determines if the read-only Consul peering functions can be used.
func (n *namespaceAuthorizer) PeeringRead(ctx *AuthorizerContext) EnforcementDecision {
	// Peering rules are only allowed in the default namespace.
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.PeeringRead(ctx)
	}
	// Default to OperatorRead access.
	return authz.OperatorRead(ctx)
}

// PeeringWrite determines if the state-changing Consul peering functions can be used.
func (n *namespaceAuthorizer) PeeringWrite(ctx *AuthorizerContext) EnforcementDecision {
	// Peering rules are only allowed in the default namespace.
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.PeeringWrite(ctx)
	}

	// Default to OperatorWrite access.
	return authz.OperatorWrite(ctx)
}

// OperatorRead determines if the read-only Consul operator functions can be used.
func (n *namespaceAuthorizer) OperatorRead(ctx *AuthorizerContext) EnforcementDecision {
	// operator rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.OperatorRead(ctx)
	}
	return Default
}

// OperatorWrite determines if the state-changing Consul operator functions can be used.
func (n *namespaceAuthorizer) OperatorWrite(ctx *AuthorizerContext) EnforcementDecision {
	// operator rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.OperatorWrite(ctx)
	}

	return Default
}

// PreparedQueryRead determines if a specific prepared query can be read
// to show its contents (this is not used for execution).
func (n *namespaceAuthorizer) PreparedQueryRead(query string, ctx *AuthorizerContext) EnforcementDecision {
	// prepared query rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.PreparedQueryRead(query, ctx)
	}
	return Default
}

// PreparedQueryWrite determines if a specific prepared query can be
// created, modified, or deleted.
func (n *namespaceAuthorizer) PreparedQueryWrite(query string, ctx *AuthorizerContext) EnforcementDecision {
	// prepared query rules are only allowed in the default namespace
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.PreparedQueryWrite(query, ctx)
	}

	return Default
}

// ServiceRead checks for permission to read a given service
func (n *namespaceAuthorizer) ServiceRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceRead(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceRead(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// ServiceReadPrefix checks for permission to read a service within the given prefix.
func (n *namespaceAuthorizer) ServiceReadPrefix(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceReadPrefix(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceReadPrefix(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// ServiceReadAllInAnyNamespace will check whether all services can be read in any namespace of
// this partition or partition_prefix authorizer.
//
// We will return Allow upon encountering a namespace or namespace_prefix rule containing
// `service_prefix "" { policy = "<read | write>" }`.
func (n *namespaceAuthorizer) ServiceReadAllInAnyNamespace(ctx *AuthorizerContext) EnforcementDecision {
	return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
		return authz.ServiceReadAll(ctx)
	})
}

func (n *namespaceAuthorizer) ServiceReadAll(ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.allAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.ServiceReadAll(ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceReadAll(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceReadAll(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// ServiceWrite checks for permission to create or update a given
// service
func (n *namespaceAuthorizer) ServiceWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceWrite(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceWrite(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

func (n *namespaceAuthorizer) ServiceWriteAny(ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.ServiceWriteAny(ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceWriteAny(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceWriteAny(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// SessionRead checks for permission to read sessions for a given node.
func (n *namespaceAuthorizer) SessionRead(node string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.SessionRead(node, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.SessionRead(node, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// SessionWrite checks for permission to create sessions for a given node.
func (n *namespaceAuthorizer) SessionWrite(node string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(n.targetNamespace(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.SessionWrite(node, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.SessionWrite(node, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// Snapshot checks for permission to take and restore snapshots.
func (n *namespaceAuthorizer) Snapshot(ctx *AuthorizerContext) EnforcementDecision {
	// Snapshotting still requires acl:write because it will contain token secrets
	// We cannot just call n.ACLWrite because ACLs can be namespaced where Snapshotting happens
	// universally. Therefore we only consider ACL permissions defined within the default Namespace.
	authz, _ := n.getAuthorizersForNamespace(n.config.GetDefaultNamespaceName())
	if authz != nil {
		return authz.ACLWrite(ctx)
	}
	return Default
}

// TrafficPermissionsRead determines if specific traffic permissions can be read.
func (n *namespaceAuthorizer) TrafficPermissionsRead(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.anyAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.TrafficPermissionsRead(prefix, ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.TrafficPermissionsRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.TrafficPermissionsRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// TrafficPermissionsWrite determines if specific traffic permissions can be
// created, modified, or deleted.
func (n *namespaceAuthorizer) TrafficPermissionsWrite(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	ns := n.targetNamespace(ctx)

	if ns == n.config.GetWildcardNamespaceName() {
		return n.allAllowed(func(authz *policyAuthorizer) EnforcementDecision {
			return authz.TrafficPermissionsWrite(prefix, ctx)
		})
	}

	exactAuthz, prefixAuthz := n.getAuthorizersForNamespace(ns)
	if exactAuthz != nil {
		if decision := exactAuthz.TrafficPermissionsWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.TrafficPermissionsWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// NamespaceRead checks for permissions to read or list namespaces
func (n *namespaceAuthorizer) NamespaceRead(ns string, _ *AuthorizerContext) EnforcementDecision {
	var decision = Default

	// First look for an explicit policy = read via a namespace resource block
	n.namespaces.WalkPath(ns, func(path string, leafRaw interface{}) bool {
		leaf := leafRaw.(*namespaceAuthorizerRadixLeaf)
		if leaf.exact != nil && path == ns {
			thisDecision := enforce(leaf.access, AccessRead)
			if thisDecision != Default {
				decision = thisDecision
				return true
			}
		}
		if leaf.prefix != nil {
			thisDecision := enforce(leaf.access, AccessRead)
			if thisDecision != Default {
				decision = thisDecision
			}
		}
		return false
	})
	if decision != Default {
		return decision
	}

	// Next check if the rules grant read access on any resource in the namespace
	n.namespaces.WalkPath(ns, func(path string, leafRaw interface{}) bool {
		leaf := leafRaw.(*namespaceAuthorizerRadixLeaf)
		if leaf.exact != nil && path == ns && leaf.exactNSRead {
			decision = Allow
		} else if leaf.prefix != nil && leaf.prefixNSRead {
			decision = Allow
		}
		return false
	})
	return decision
}

// NamespaceWrite checks for permissions to create, update or delete namespaces
func (n *namespaceAuthorizer) NamespaceWrite(ns string, _ *AuthorizerContext) EnforcementDecision {
	var decision = Default

	n.namespaces.WalkPath(ns, func(path string, leafRaw interface{}) bool {
		leaf := leafRaw.(*namespaceAuthorizerRadixLeaf)
		if leaf.exact != nil && path == ns {
			thisDecision := enforce(leaf.access, AccessWrite)
			if thisDecision != Default {
				decision = thisDecision
				return true
			}
		}
		if leaf.prefix != nil {
			thisDecision := enforce(leaf.access, AccessWrite)
			if thisDecision != Default {
				decision = thisDecision
			}
		}
		return false
	})
	return decision
}

func (n *namespaceAuthorizer) ToAllowAuthorizer() AllowAuthorizer {
	return AllowAuthorizer{Authorizer: n}
}

type partitionAuthorizer struct {
	// defaultPartition to use when the AuthorizerContext hasn't set the Partition field
	config *Config

	// partitions is a tree of partitionAuthorizerRadixLeaf used to look up a
	// partition by prefix or exact name match.
	partitions *radix.Tree
}

// partitionAuthorizerRadixLeaf is used as the main structure
// for storing in the radix.Tree within the partitionAuthorizer
type partitionAuthorizerRadixLeaf struct {
	exact  *namespaceAuthorizer
	prefix *namespaceAuthorizer
}

func newPartitionAuthorizer(policies []*Policy, entConfig *Config) (*partitionAuthorizer, error) {
	authz := &partitionAuthorizer{
		config:     entConfig,
		partitions: radix.New(),
	}

	// Not only will this merge the top level rules that don't have an explicit partition
	// but will also merge the policy rules associated with each partition. The end result
	// is that we have 1 set of un-partitioned policyRules and 1 set of policyRules for each
	// partition. We still need to merge the un-partitioned policyRules with any rules
	// for the same partition but explicitly defined.
	policy := MergePolicies(policies)

	defaultInserted := false
	for _, partitionRule := range policy.EnterprisePolicyRules.Partitions {
		// Initialize the namespace authorizer for this partition.
		var nsCtx PolicyMerger
		nsCtx.init()

		// need to merge these rules with the un-partitioned rules
		nsCtx.policyRulesMergeContext.merge(&partitionRule.PolicyRules)
		if partitionRule.Partition == entConfig.GetDefaultPartitionName() {
			nsCtx.policyRulesMergeContext.merge(&policy.PolicyRules)
			defaultInserted = true
		}

		// Pass the namespace rules and the partition-level rules to create a namespace
		// authorizer for this partition and insert it in the radix tree.
		nsPolicy := nsCtx.Policy()
		nsPolicy.Namespaces = partitionRule.Namespaces
		nsPolicy.NamespacePrefixes = partitionRule.NamespacePrefixes
		nsAuthz, err := newNamespaceAuthorizer(nsPolicy, entConfig)
		if err != nil {
			return nil, err
		}
		authz.insertPartitionIntoRadix(partitionRule.Partition, nsAuthz, false)
	}

	if !defaultInserted {
		nsAuthz, err := newNamespaceAuthorizer(policy, entConfig)
		if err != nil {
			return nil, err
		}

		authz.insertPartitionIntoRadix(entConfig.GetDefaultPartitionName(), nsAuthz, false)
	}

	for _, partitionRule := range policy.EnterprisePolicyRules.PartitionPrefixes {
		var nsCtx PolicyMerger
		nsCtx.init()
		nsCtx.policyRulesMergeContext.merge(&partitionRule.PolicyRules)

		// Pass the namespace rules and the partition-level rules to create a namespace
		// authorizer for this partition prefix and insert it in the radix tree.
		nsPolicy := nsCtx.Policy()
		nsPolicy.Namespaces = partitionRule.Namespaces
		nsPolicy.NamespacePrefixes = partitionRule.NamespacePrefixes
		nsAuthz, err := newNamespaceAuthorizer(nsPolicy, entConfig)
		if err != nil {
			return nil, err
		}
		authz.insertPartitionIntoRadix(partitionRule.Partition, nsAuthz, true)
	}

	return authz, nil
}

func (p *partitionAuthorizer) targetPartition(ctx *AuthorizerContext) string {
	if ctx != nil && ctx.Partition != "" {
		return ctx.Partition
	}
	return p.config.GetDefaultPartitionName()
}

func (p *partitionAuthorizer) getAuthorizersForPartition(partition string) (exact *namespaceAuthorizer, prefix *namespaceAuthorizer) {
	p.partitions.WalkPath(partition, func(path string, leaf interface{}) bool {
		authorizers := leaf.(*partitionAuthorizerRadixLeaf)
		if authorizers.exact != nil && path == partition {
			exact = authorizers.exact
		}
		if authorizers.prefix != nil {
			prefix = authorizers.prefix
		}
		return false
	})
	return exact, prefix
}

func (p *partitionAuthorizer) insertPartitionIntoRadix(partition string, authz *namespaceAuthorizer, prefix bool) {
	var partLeaf *partitionAuthorizerRadixLeaf
	leaf, found := p.partitions.Get(partition)
	if found {
		partLeaf = leaf.(*partitionAuthorizerRadixLeaf)
	} else {
		partLeaf = &partitionAuthorizerRadixLeaf{}
		p.partitions.Insert(partition, partLeaf)
	}

	if prefix {
		partLeaf.prefix = authz
	} else {
		partLeaf.exact = authz
	}
}

func (p *partitionAuthorizer) anyAllowed(auth func(*namespaceAuthorizer) EnforcementDecision) EnforcementDecision {
	return anyAllowed(p.partitions, func(raw interface{}, prefixOnly bool) EnforcementDecision {
		leaf := raw.(*partitionAuthorizerRadixLeaf)
		decision := Default

		if leaf.prefix != nil {
			decision = auth(leaf.prefix)
		}

		if prefixOnly || decision == Allow || leaf.exact == nil {
			return decision
		}

		return auth(leaf.exact)
	})
}

func (p *partitionAuthorizer) allAllowed(auth func(*namespaceAuthorizer) EnforcementDecision) EnforcementDecision {
	return allAllowed(p.partitions, func(raw interface{}, prefixOnly bool) EnforcementDecision {
		leaf := raw.(*partitionAuthorizerRadixLeaf)
		prefixDecision := Default

		if leaf.prefix != nil {
			prefixDecision = auth(leaf.prefix)
		}

		if prefixOnly || prefixDecision == Deny || leaf.exact == nil {
			return prefixDecision
		}

		decision := auth(leaf.exact)

		if decision == Default {
			// basically this means defer to the prefix decision
			// as the authorizer made no decision with an exact
			// match rule.
			return prefixDecision
		}

		return decision
	})
}

// ACLRead checks for permission to list all the ACLs
func (p *partitionAuthorizer) ACLRead(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ACLRead(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ACLRead(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// ACLWrite checks for permission to manipulate ACLs
func (p *partitionAuthorizer) ACLWrite(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ACLWrite(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ACLWrite(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// AgentRead checks for permission to read from agent endpoints for a
// given node.
func (p *partitionAuthorizer) AgentRead(node string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.AgentRead(node, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.AgentRead(node, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// AgentWrite checks for permission to make changes via agent endpoints
// for a given node.
func (p *partitionAuthorizer) AgentWrite(node string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.AgentWrite(node, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.AgentWrite(node, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// EventRead determines if a specific event can be queried.
func (p *partitionAuthorizer) EventRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	// TODO(partitions): decide if events should be partitioned

	// event rules are only allowed in the default partition
	exactAuthz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if exactAuthz != nil {
		return exactAuthz.EventRead(name, ctx)
	}
	return Default
}

// EventWrite determines if a specific event may be fired.
func (p *partitionAuthorizer) EventWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	// TODO(partitions): decide if events should be partitioned

	// event rules are only allowed in the default partition
	exactAuthz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if exactAuthz != nil {
		return exactAuthz.EventWrite(name, ctx)
	}
	return Default
}

// IdentityRead checks for permission to read a given workload identity.
func (p *partitionAuthorizer) IdentityRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityRead(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityRead(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IdentityReadAllInAnyNamespaceOfPartition will check whether all workload identities
// can be read in any namespace of the partition specified in the authorizer context.
func (p *partitionAuthorizer) IdentityReadAllInAnyNamespaceOfPartition(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityReadAllInAnyNamespace(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityReadAllInAnyNamespace(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IdentityReadAll checks for permission to read all workload identities.
func (p *partitionAuthorizer) IdentityReadAll(ctx *AuthorizerContext) EnforcementDecision {
	partition := p.targetPartition(ctx)

	if partition == p.config.GetWildcardPartitionName() {
		return p.allAllowed(func(authz *namespaceAuthorizer) EnforcementDecision {
			return authz.IdentityReadAll(ctx)
		})
	}

	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityReadAll(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityReadAll(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IdentityWrite checks for permission to create or update a given
// workload identity.
func (p *partitionAuthorizer) IdentityWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityWrite(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityWrite(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IdentityWriteAny checks for write permission on any workload identity.
func (p *partitionAuthorizer) IdentityWriteAny(ctx *AuthorizerContext) EnforcementDecision {
	partition := p.targetPartition(ctx)

	if partition == p.config.GetWildcardPartitionName() {
		return p.anyAllowed(func(authz *namespaceAuthorizer) EnforcementDecision {
			return authz.IdentityWriteAny(ctx)
		})
	}

	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(partition)
	if exactAuthz != nil {
		if decision := exactAuthz.IdentityWriteAny(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IdentityWriteAny(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IntentionDefaultAllow determines the default authorized behavior
// when no intentions match a Connect request.
func (p *partitionAuthorizer) IntentionDefaultAllow(ctx *AuthorizerContext) EnforcementDecision {
	// this only makes sense to defer to some default root policy
	return Default
}

// IntentionRead determines if a specific intention can be read.
func (p *partitionAuthorizer) IntentionRead(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IntentionRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IntentionRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// IntentionWrite determines if a specific intention can be
// created, modified, or deleted.
func (p *partitionAuthorizer) IntentionWrite(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.IntentionWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.IntentionWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyList checks for permission to list keys under a prefix
func (p *partitionAuthorizer) KeyList(keyPrefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyList(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyList(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyRead checks for permission to read a given key
func (p *partitionAuthorizer) KeyRead(key string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyRead(key, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyRead(key, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyWrite checks for permission to write a given key
func (p *partitionAuthorizer) KeyWrite(key string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyWrite(key, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyWrite(key, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyWritePrefix checks for permission to write to an
// entire key prefix. This means there must be no sub-policies
// that deny a write.
func (p *partitionAuthorizer) KeyWritePrefix(keyPrefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.KeyWritePrefix(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.KeyWritePrefix(keyPrefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// KeyringRead determines if the encryption keyring used in
// the gossip layer can be read.
func (p *partitionAuthorizer) KeyringRead(ctx *AuthorizerContext) EnforcementDecision {
	// Keyring rules can only be set in the default partition
	authz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if authz != nil {
		return authz.KeyringRead(ctx)
	}
	return Default
}

// KeyringWrite determines if the keyring can be manipulated
func (p *partitionAuthorizer) KeyringWrite(ctx *AuthorizerContext) EnforcementDecision {
	// Keyring rules can only be set in the default partition
	authz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if authz != nil {
		return authz.KeyringWrite(ctx)
	}
	return Default
}

// MeshRead determines if the read-only Consul mesh functions can be used.
func (p *partitionAuthorizer) MeshRead(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.MeshRead(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.MeshRead(ctx); decision != Default {
			return decision
		}
	}
	// Default to OperatorRead access.
	return p.OperatorRead(ctx)
}

// MeshWrite determines if the state-changing Consul mesh functions can be used.
func (p *partitionAuthorizer) MeshWrite(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.MeshWrite(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.MeshWrite(ctx); decision != Default {
			return decision
		}
	}

	// Default to OperatorWrite access.
	return p.OperatorWrite(ctx)
}

// PeeringRead determines if the read-only Consul peering functions can be used.
func (p *partitionAuthorizer) PeeringRead(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.PeeringRead(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.PeeringRead(ctx); decision != Default {
			return decision
		}
	}
	// Default to OperatorRead access.
	return p.OperatorRead(ctx)
}

// PeeringWrite determines if the state-changing Consul peering functions can be used.
func (p *partitionAuthorizer) PeeringWrite(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.PeeringWrite(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.PeeringWrite(ctx); decision != Default {
			return decision
		}
	}

	// Default to OperatorWrite access.
	return p.OperatorWrite(ctx)
}

// NodeRead checks for permission to read (discover) a given node.
func (p *partitionAuthorizer) NodeRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	if ctx.PeerOrEmpty() == "" {
		exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
		if exactAuthz != nil {
			if decision := exactAuthz.NodeRead(name, ctx); decision != Default {
				return decision
			}
		}
		if prefixAuthz != nil {
			if decision := prefixAuthz.NodeRead(name, ctx); decision != Default {
				return decision
			}
		}
	}

	if ctx == nil {
		ctx = p.config.DefaultAuthorizerContext()
	}

	// When reading a node imported from a peer we consider it to be allowed when:
	//  - The request comes from a locally authenticated service, meaning that it
	//    has service:write permissions on some name.
	//  - The requester has permissions to read all nodes in a namespace of its local cluster,
	//    therefore it can also read imported nodes. While nodes themselves aren't
	//    namespaced, rules for reading nodes are.
	//
	// Note that these conditions may be satisfied by a token in a partition other
	// than the one of the requested resource. For example, an admin with a global
	// management token can read imports from ALL partitions in the datacenter.
	if ctx.Peer != "" {
		newCtx := AuthorizerContext{
			Partition: ctx.Partition,
			Namespace: WildcardName,
			Peer:      "",
		}
		if p.ServiceWriteAny(&newCtx) == Allow {
			return Allow
		}
		return p.NodeReadAllInAnyNamespaceOfPartition(&newCtx)

		// If data from a peer is being queried we do not continue below to consider
		// exports for partitions in the datacenter. We do not support transitive imports
		// where a service is imported via a peering and then locally exported to a
		// different partition.
	}

	// If the local config or exports fetcher are not present then we cannot evaluate
	// partition exports below.
	if p.config == nil || p.config.ExportFetcher == nil {
		return Default
	}

	// At this point we are querying for a node that is not imported from a peer, and
	// that we do not have direct permissions to read. Therefore we may be able to read it
	// because a local partition exported services via the exported-services config entry.
	// However, that only applies if the local partition of the token does not match
	// the partition of the resource being requested. If the partition does match then
	// the exports have no influence and we return the default decision.
	if p.config.ACLIdentityPartition == ctx.Partition {
		return Default
	}

	exports := p.config.ExportFetcher.ExportsForPartition(ctx.Partition)
	consumers := exports.consumersForNode()

	if p.canWriteToConsumer(consumers) == Allow || p.canReadAllNodesInConsumer(consumers) == Allow {
		return Allow
	}
	return Default
}

// NodeReadAllInAnyNamespaceOfPartition will check whether all nodes can be read in any namespace
// of the partition specified in the authorizer context.
func (p *partitionAuthorizer) NodeReadAllInAnyNamespaceOfPartition(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.NodeReadAllInAnyNamespace(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.NodeReadAllInAnyNamespace(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

func (p *partitionAuthorizer) NodeReadAll(ctx *AuthorizerContext) EnforcementDecision {
	partition := p.targetPartition(ctx)

	if partition == p.config.GetWildcardPartitionName() {
		return p.allAllowed(func(authz *namespaceAuthorizer) EnforcementDecision {
			return authz.NodeReadAll(ctx)
		})
	}

	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.NodeReadAll(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.NodeReadAll(ctx); decision != Default {
			return decision
		}
	}

	return Default
}

// NodeWrite checks for permission to create or update (register) given node.
func (p *partitionAuthorizer) NodeWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.NodeWrite(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.NodeWrite(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// OperatorRead determines if the read-only Consul operator functions can be used.
func (p *partitionAuthorizer) OperatorRead(ctx *AuthorizerContext) EnforcementDecision {
	// Operator rules can only be set in the default partition
	authz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if authz != nil {
		return authz.OperatorRead(ctx)
	}
	return Default
}

// OperatorWrite determines if the state-changing Consul operator functions can be used.
func (p *partitionAuthorizer) OperatorWrite(ctx *AuthorizerContext) EnforcementDecision {
	// Operator rules can only be set in the default partition
	authz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if authz != nil {
		return authz.OperatorWrite(ctx)
	}

	return Default
}

// PreparedQueryRead determines if a specific prepared query can be read
// to show its contents (this is not used for execution).
func (p *partitionAuthorizer) PreparedQueryRead(query string, ctx *AuthorizerContext) EnforcementDecision {
	// TODO(partitions): decide if prepared queries should be partitioned

	// query rules are only allowed in the default partition
	exactAuthz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if exactAuthz != nil {
		return exactAuthz.PreparedQueryRead(query, ctx)
	}

	return Default
}

// PreparedQueryWrite determines if a specific prepared query can be
// created, modified, or deleted.
func (p *partitionAuthorizer) PreparedQueryWrite(query string, ctx *AuthorizerContext) EnforcementDecision {
	// TODO(partitions): decide if prepared queries should be partitioned

	// query rules are only allowed in the default partition
	exactAuthz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if exactAuthz != nil {
		return exactAuthz.PreparedQueryWrite(query, ctx)
	}

	return Default
}

// ServiceRead checks for permission to read a given service
func (p *partitionAuthorizer) ServiceRead(name string, ctx *AuthorizerContext) EnforcementDecision {
	if ctx.PeerOrEmpty() == "" {
		exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
		if exactAuthz != nil {
			if decision := exactAuthz.ServiceRead(name, ctx); decision != Default {
				return decision
			}
		}
		if prefixAuthz != nil {
			if decision := prefixAuthz.ServiceRead(name, ctx); decision != Default {
				return decision
			}
		}
	}

	if ctx == nil {
		ctx = p.config.DefaultAuthorizerContext()
	}

	// When reading a service imported from a peer we consider it to be allowed when:
	//  - The request comes from a locally authenticated service, meaning that it
	//    has service:write permissions on some name.
	//  - The requester has permissions to read all services in a namespace of its local cluster,
	//    therefore it can also read imported services.
	//
	// Note that these conditions may be satisfied by a token in a partition other
	// than the one of the requested resource. For example, an admin with a global
	// management token can read imports from ALL partitions in the datacenter.
	if ctx.Peer != "" {
		newCtx := AuthorizerContext{
			Partition: ctx.Partition,
			Namespace: WildcardName,
			Peer:      "",
		}
		if p.ServiceWriteAny(&newCtx) == Allow {
			return Allow
		}
		return p.ServiceReadAllInAnyNamespaceOfPartition(&newCtx)

		// If data from a peer is being queried we do not continue below to consider
		// exports for partitions in the datacenter. We do not support transitive imports
		// where a service is imported via a peering and then locally exported to a
		// different partition.
	}

	// If the local config or exports fetcher are not present then we cannot evaluate
	// partition exports below.
	if p.config == nil || p.config.ExportFetcher == nil {
		return Default
	}

	// At this point we are querying for a service that is not imported from a peer, and
	// that we do not have direct permissions to read. Therefore, we may be able to read it
	// because a local partition exported to our partition via the exported-services config entry.
	// However, that only applies if the local partition of the token does NOT match
	// the partition of the resource being requested.
	//
	// If the partition does match then the exports have no influence, and we return the default decision.
	if p.config.ACLIdentityPartition == ctx.Partition {
		return Default
	}

	exports := p.config.ExportFetcher.ExportsForPartition(ctx.Partition)
	consumers := exports.consumersForService(name, ctx.Namespace)

	if p.canWriteToConsumer(consumers) == Allow || p.canReadAllServicesInNamespaceOfConsumer(consumers) == Allow {
		return Allow
	}
	return Default
}

// ServiceReadPrefix checks for permission to read a service within the given prefix.
func (p *partitionAuthorizer) ServiceReadPrefix(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceReadPrefix(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceReadPrefix(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// Returns true if there is an export to the partition of the ACL token.
// For services we check if the given name is exported.
// For nodes we check if any service is exported.
func partitionIsConsumer(localPartition string, consumers []string) bool {
	for _, d := range consumers {
		if d == localPartition {
			return true
		}
	}
	return false
}

func (p *partitionAuthorizer) canReadAllNodesInConsumer(consumers []string) EnforcementDecision {
	// If the token's partition is non-default and a service has been exported to it,
	// verify we have node:read to all nodes in the partition.
	if p.config.ACLIdentityPartition != p.config.GetDefaultPartitionName() {
		if !partitionIsConsumer(p.config.ACLIdentityPartition, consumers) {
			// There is no export to the local partition, so there is nothing to do.
			return Default
		}
		ctx := AuthorizerContext{Partition: p.config.ACLIdentityPartition}
		return p.NodeReadAllInAnyNamespaceOfPartition(&ctx)
	}

	// The token is in the default partition, so we have to check if we have permissions to read all
	// nodes in any of the partitions the service has been exported to.
	// Tokens in the default partition are a special case because they can have permissions in other partitions.
	for _, consumer := range consumers {
		ctx := AuthorizerContext{Partition: consumer}
		if p.NodeReadAllInAnyNamespaceOfPartition(&ctx) == Allow {
			return Allow
		}
	}
	return Default
}

func (p *partitionAuthorizer) canReadAllServicesInNamespaceOfConsumer(consumers []string) EnforcementDecision {
	// If the token's partition is non-default and the service has been exported to it,
	// verify we have service:read to all services in the partition.
	if p.config.ACLIdentityPartition != p.config.GetDefaultPartitionName() {
		if !partitionIsConsumer(p.config.ACLIdentityPartition, consumers) {
			// There is no export to the local partition, so there is nothing to do.
			return Default
		}
		ctx := AuthorizerContext{Partition: p.config.ACLIdentityPartition}
		return p.ServiceReadAllInAnyNamespaceOfPartition(&ctx)
	}

	// The token is in the default partition, so we have to check if we have permissions to read all
	// nodes in any of the partitions the service has been exported to.
	// Tokens in the default partition are a special case because they can have permissions in other partitions.
	for _, consumer := range consumers {
		ctx := AuthorizerContext{Partition: consumer}
		if p.ServiceReadAllInAnyNamespaceOfPartition(&ctx) == Allow {
			return Allow
		}
	}
	return Default
}

func (p *partitionAuthorizer) canWriteToConsumer(consumers []string) EnforcementDecision {
	// If the token's partition is non-default and the service has been exported to it,
	// verify we have service:write to any service in the partition.
	wildcardNS := &AuthorizerContext{Namespace: WildcardName}

	if p.config.ACLIdentityPartition != p.config.GetDefaultPartitionName() {
		if !partitionIsConsumer(p.config.ACLIdentityPartition, consumers) {
			// There is no export to the local partition, so there is nothing to do.
			return Default
		}
		exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.config.ACLIdentityPartition)
		if exactAuthz != nil {
			if decision := exactAuthz.ServiceWriteAny(wildcardNS); decision != Default {
				return decision
			}
		}
		if prefixAuthz != nil {
			if decision := prefixAuthz.ServiceWriteAny(wildcardNS); decision != Default {
				return decision
			}
		}
		return Default
	}

	// The token is in the default partition, so we have to check if we have service:write for
	// any of the partitions the service has been exported to.
	// Tokens in the default partition are a special case because they can have permissions in other partitions.
	for _, consumer := range consumers {
		ctx := AuthorizerContext{Partition: consumer}
		if p.ServiceWriteAny(&ctx) == Allow {
			return Allow
		}
	}
	return Default
}

// ServiceReadAllInAnyNamespaceOfPartition will check whether all services can be read in any namespace
// of the partition specified in the authorizer context.
func (p *partitionAuthorizer) ServiceReadAllInAnyNamespaceOfPartition(ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceReadAllInAnyNamespace(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceReadAllInAnyNamespace(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

func (p *partitionAuthorizer) ServiceReadAll(ctx *AuthorizerContext) EnforcementDecision {
	partition := p.targetPartition(ctx)

	if partition == p.config.GetWildcardPartitionName() {
		return p.allAllowed(func(authz *namespaceAuthorizer) EnforcementDecision {
			return authz.ServiceReadAll(ctx)
		})
	}

	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceReadAll(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceReadAll(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// ServiceWrite checks for permission to create or update a given
// service
func (p *partitionAuthorizer) ServiceWrite(name string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceWrite(name, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceWrite(name, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

func (p *partitionAuthorizer) ServiceWriteAny(ctx *AuthorizerContext) EnforcementDecision {
	partition := p.targetPartition(ctx)

	if partition == p.config.GetWildcardPartitionName() {
		return p.anyAllowed(func(authz *namespaceAuthorizer) EnforcementDecision {
			return authz.ServiceWriteAny(ctx)
		})
	}

	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(partition)
	if exactAuthz != nil {
		if decision := exactAuthz.ServiceWriteAny(ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.ServiceWriteAny(ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// SessionRead checks for permission to read sessions for a given node.
func (p *partitionAuthorizer) SessionRead(node string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.SessionRead(node, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.SessionRead(node, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// SessionWrite checks for permission to create sessions for a given node.
func (p *partitionAuthorizer) SessionWrite(node string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.SessionWrite(node, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.SessionWrite(node, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// Snapshot checks for permission to take and restore snapshots.
func (p *partitionAuthorizer) Snapshot(ctx *AuthorizerContext) EnforcementDecision {
	// Snapshotting still requires acl:write because it will contain token secrets
	// We cannot just call n.ACLWrite because ACLs can be partitioned where Snapshotting happens
	// universally. Therefore we only consider ACL permissions defined within the default Paartition.
	authz, _ := p.getAuthorizersForPartition(p.config.GetDefaultPartitionName())
	if authz != nil {
		return authz.ACLWrite(ctx)
	}
	return Default
}

// TrafficPermissionsRead determines if a specific traffic permissions can be read.
func (p *partitionAuthorizer) TrafficPermissionsRead(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.TrafficPermissionsRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.TrafficPermissionsRead(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// TrafficPermissionsWrite determines if specific traffic permissions can be
// created, modified, or deleted.
func (p *partitionAuthorizer) TrafficPermissionsWrite(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.TrafficPermissionsWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.TrafficPermissionsWrite(prefix, ctx); decision != Default {
			return decision
		}
	}
	return Default
}

// NamespaceRead checks for permissions to read or list namespaces
func (p *partitionAuthorizer) NamespaceRead(ns string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.NamespaceRead(ns, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.NamespaceRead(ns, ctx); decision != Default {
			return decision
		}
	}

	// default to the OperatorRead access
	return p.OperatorRead(ctx)
}

// NamespaceWrite checks for permissions to create, update or delete namespaces
func (p *partitionAuthorizer) NamespaceWrite(ns string, ctx *AuthorizerContext) EnforcementDecision {
	exactAuthz, prefixAuthz := p.getAuthorizersForPartition(p.targetPartition(ctx))
	if exactAuthz != nil {
		if decision := exactAuthz.NamespaceWrite(ns, ctx); decision != Default {
			return decision
		}
	}
	if prefixAuthz != nil {
		if decision := prefixAuthz.NamespaceWrite(ns, ctx); decision != Default {
			return decision
		}
	}

	return p.OperatorWrite(ctx)
}

func (p *partitionAuthorizer) ToAllowAuthorizer() AllowAuthorizer {
	return AllowAuthorizer{Authorizer: p}
}
