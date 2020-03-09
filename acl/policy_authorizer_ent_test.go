// +build consulent

package acl

import (
	"fmt"
	"testing"

	"github.com/armon/go-radix"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
	"github.com/stretchr/testify/require"
)

// Note that many of the policy authorizer tests still live in acl_test.go. These utilize a default policy or layer
// up multiple authorizers just like before the latest overhaul of the ACL package. To reduce the code diff and to
// ensure compatibility from version to version those tests have been only minimally altered. The tests in this
// file are specific to the newer functionality.
func TestPolicyAuthorizerEnt(t *testing.T) {
	t.Parallel()

	type aclCheck struct {
		name   string
		prefix string
		check  func(t *testing.T, authz Authorizer, prefix string, entCtx *AuthorizerContext)
		entCtx *AuthorizerContext
	}

	type aclTest struct {
		policy *Policy
		checks []aclCheck
	}

	cases := map[string]aclTest{
		// This test ensures that if the policy doesn't define a rule then the policy authorizer will
		// return no concrete enforcement decision. This allows deferring to some defaults in another
		// authorizer including usage of a default overall policy of "deny"
		"Defaults": aclTest{
			policy: &Policy{},
			checks: []aclCheck{
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceWrite", prefix: "foo", check: checkDefaultNamespaceWrite},
			},
		},
		// The next batch of "Namespace Read - *" tests are meant to ensure that granting read
		// access on any resource within a namespace will also grant namespace:read on the
		// namespace itself.
		"Namespace Read - Operator": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Operator: PolicyRead,
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "baz", check: checkAllowNamespaceRead},
			},
		},
		"Namespace Read - Agent": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Agents: []*AgentRule{
						&AgentRule{
							Node:   "bar",
							Policy: PolicyRead,
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Agent Prefix": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					AgentPrefixes: []*AgentRule{
						&AgentRule{
							Node:   "bar",
							Policy: PolicyRead,
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Event": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Events: []*EventRule{
						&EventRule{
							Event:  "bar",
							Policy: PolicyRead,
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Event Prefix": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					EventPrefixes: []*EventRule{
						&EventRule{
							Event:  "bar",
							Policy: PolicyRead,
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - PreparedQuery": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					PreparedQueries: []*PreparedQueryRule{
						&PreparedQueryRule{
							Prefix: "bar",
							Policy: PolicyRead,
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - PreparedQuery Prefix": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					PreparedQueryPrefixes: []*PreparedQueryRule{
						&PreparedQueryRule{
							Prefix: "bar",
							Policy: PolicyRead,
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Keyring": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Keyring: PolicyRead,
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - ACL": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					ACL: PolicyRead,
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Node Exact": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Nodes: []*NodeRule{
						&NodeRule{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Nodes: []*NodeRule{
									&NodeRule{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Node Prefix": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					NodePrefixes: []*NodeRule{
						&NodeRule{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{
									&NodeRule{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Service Exact": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Services: []*ServiceRule{
						&ServiceRule{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									&ServiceRule{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Service Prefix": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					ServicePrefixes: []*ServiceRule{
						&ServiceRule{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Key Exact": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Keys: []*KeyRule{
						&KeyRule{
							Prefix: "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Keys: []*KeyRule{
									&KeyRule{
										Prefix: "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Key Prefix": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					KeyPrefixes: []*KeyRule{
						&KeyRule{
							Prefix: "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Session Exact": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					Sessions: []*SessionRule{
						&SessionRule{
							Node:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Sessions: []*SessionRule{
									&SessionRule{
										Node:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Session Prefix": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					SessionPrefixes: []*SessionRule{
						&SessionRule{
							Node:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		// This test is designed to ensure that in the presence of any rule type we only allow
		// namespace read if any of those rules are read. In particular this test creates a policy
		// with all rules in both a default and non-default namespace and ensures that the
		// authorizer will deny namespace:read
		"Namespace Read Denied": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					ACL:      PolicyDeny,
					Keyring:  PolicyDeny,
					Operator: PolicyDeny,
					Agents: []*AgentRule{
						&AgentRule{Node: "bar", Policy: PolicyDeny},
					},
					AgentPrefixes: []*AgentRule{
						&AgentRule{Node: "bar", Policy: PolicyDeny},
					},
					Keys: []*KeyRule{
						&KeyRule{Prefix: "bar", Policy: PolicyDeny},
					},
					KeyPrefixes: []*KeyRule{
						&KeyRule{Prefix: "bar", Policy: PolicyDeny},
					},
					Nodes: []*NodeRule{
						&NodeRule{Name: "bar", Policy: PolicyDeny},
					},
					NodePrefixes: []*NodeRule{
						&NodeRule{Name: "bar", Policy: PolicyDeny},
					},
					Services: []*ServiceRule{
						&ServiceRule{Name: "bar", Policy: PolicyDeny},
					},
					ServicePrefixes: []*ServiceRule{
						&ServiceRule{Name: "bar", Policy: PolicyDeny},
					},
					Events: []*EventRule{
						&EventRule{Event: "bar", Policy: PolicyDeny},
					},
					EventPrefixes: []*EventRule{
						&EventRule{Event: "bar", Policy: PolicyDeny},
					},
					PreparedQueries: []*PreparedQueryRule{
						&PreparedQueryRule{Prefix: "bar", Policy: PolicyDeny},
					},
					PreparedQueryPrefixes: []*PreparedQueryRule{
						&PreparedQueryRule{Prefix: "bar", Policy: PolicyDeny},
					},
					Sessions: []*SessionRule{
						&SessionRule{Node: "bar", Policy: PolicyDeny},
					},
					SessionPrefixes: []*SessionRule{
						&SessionRule{Node: "bar", Policy: PolicyDeny},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								Keys: []*KeyRule{
									&KeyRule{Prefix: "bar", Policy: PolicyDeny},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{Prefix: "bar", Policy: PolicyDeny},
								},
								Nodes: []*NodeRule{
									&NodeRule{Name: "bar", Policy: PolicyDeny},
								},
								NodePrefixes: []*NodeRule{
									&NodeRule{Name: "bar", Policy: PolicyDeny},
								},
								Services: []*ServiceRule{
									&ServiceRule{Name: "bar", Policy: PolicyDeny},
								},
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{Name: "bar", Policy: PolicyDeny},
								},
								Sessions: []*SessionRule{
									&SessionRule{Node: "bar", Policy: PolicyDeny},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{Node: "bar", Policy: PolicyDeny},
								},
							},
						},
					},
				},
			},
		},
		// Test that Sentinel execution works both on unnamespaced rules and namespaced rules
		"Sentinel": aclTest{
			policy: &Policy{
				PolicyRules: PolicyRules{
					KeyPrefixes: []*KeyRule{
						&KeyRule{
							Prefix: "",
							Policy: PolicyWrite,
							EnterpriseRule: EnterpriseRule{
								Sentinel: Sentinel{
									Code:             `main = rule { key == "allow" }`,
									EnforcementLevel: "hard-mandatory",
								},
							},
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "test",
							PolicyRules: PolicyRules{
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "",
										Policy: PolicyWrite,
										EnterpriseRule: EnterpriseRule{
											Sentinel: Sentinel{
												Code:             `main = rule { key == "allow" }`,
												EnforcementLevel: "hard-mandatory",
											},
										},
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{
					name:   "DefaultNamespaceSentinelAllow",
					prefix: "foo",
					check:  checkAllowKeyWrite,
					entCtx: &AuthorizerContext{
						Namespace: "default",
						Scope: func() map[string]interface{} {
							return map[string]interface{}{
								"key":   "allow",
								"value": "foo",
								"flags": uint64(0),
							}
						},
					},
				},
				{
					name:   "DefaultNamespaceSentinelDeny",
					prefix: "foo",
					check:  checkDenyKeyWrite,
					entCtx: &AuthorizerContext{
						Namespace: "default",
						Scope: func() map[string]interface{} {
							return map[string]interface{}{
								"key":   "deny",
								"value": "foo",
								"flags": uint64(0),
							}
						},
					},
				},
				{
					name:   "ExplicitNamespaceSentinelAllow",
					prefix: "foo",
					check:  checkAllowKeyWrite,
					entCtx: &AuthorizerContext{
						Namespace: "test",
						Scope: func() map[string]interface{} {
							return map[string]interface{}{
								"key":   "allow",
								"value": "foo",
								"flags": uint64(0),
							}
						},
					},
				},
				{
					name:   "ExplicitNamespaceSentinelDeny",
					prefix: "foo",
					check:  checkDenyKeyWrite,
					entCtx: &AuthorizerContext{
						Namespace: "test",
						Scope: func() map[string]interface{} {
							return map[string]interface{}{
								"key":   "deny",
								"value": "foo",
								"flags": uint64(0),
							}
						},
					},
				},
			},
		},
		// This test ensures that exact matching rules within a namespaces will take precedence
		// over the prefix matching rules within that namespace. Another test will handle
		// namespace prefixes vs exact namespace matching.
		"Prefer Exact Matches": aclTest{
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foot",
							PolicyRules: PolicyRules{
								ACL: PolicyWrite,
								Keys: []*KeyRule{
									&KeyRule{
										Prefix: "foo",
										Policy: PolicyWrite,
									},
									&KeyRule{
										Prefix: "football",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "foot",
										Policy: PolicyRead,
									},
									&KeyRule{
										Prefix: "fo",
										Policy: PolicyRead,
									},
								},
								Nodes: []*NodeRule{
									&NodeRule{
										Name:   "ab",
										Policy: PolicyDeny,
									},
									&NodeRule{
										Name:   "ba",
										Policy: PolicyRead,
									},
									// rigging the system here. validation during parsing would
									// not allow this rule to be created but we want to verify
									// that even if somehow that were broken we still do not
									// allow write access to nodes within a namespace
									&NodeRule{
										Name:   "invalid",
										Policy: PolicyWrite,
									},
								},
								NodePrefixes: []*NodeRule{
									&NodeRule{
										Name:   "a",
										Policy: PolicyRead,
									},
									&NodeRule{
										Name:   "b",
										Policy: PolicyDeny,
									},
								},
								Services: []*ServiceRule{
									&ServiceRule{
										Name:       "foo",
										Policy:     PolicyWrite,
										Intentions: PolicyWrite,
									},
									&ServiceRule{
										Name:   "football",
										Policy: PolicyDeny,
									},
								},
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:       "foot",
										Policy:     PolicyRead,
										Intentions: PolicyRead,
									},
									&ServiceRule{
										Name:       "fo",
										Policy:     PolicyRead,
										Intentions: PolicyRead,
									},
								},
								Sessions: []*SessionRule{
									&SessionRule{
										Node:   "foo",
										Policy: PolicyWrite,
									},
									&SessionRule{
										Node:   "football",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "foot",
										Policy: PolicyRead,
									},
									&SessionRule{
										Node:   "fo",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "KeyReadPrefixAllowed", prefix: "fo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "fo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "for", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "for", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyReadAllowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyWriteAllowed", prefix: "foo", check: checkAllowKeyWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "foot", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "foot", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "foot2", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "foot2", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "food", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "food", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyReadDenied", prefix: "football", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "KeyWriteDenied", prefix: "football", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},

				{name: "NodeWriteDefault", prefix: "invalid", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "NodeReadPrefixAllowed", prefix: "aa", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "NodeReadPrefixDenied", prefix: "bb", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "NodeReadAllowed", prefix: "ba", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "NodeReadDenied", prefix: "ab", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Namespace: "foot"}},

				{name: "ServiceReadPrefixAllowed", prefix: "fo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "fo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "for", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "for", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceReadAllowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWriteAllowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "foot", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "foot", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "foot2", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "foot2", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "food", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "food", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceReadDenied", prefix: "football", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWriteDenied", prefix: "football", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},

				{name: "IntentionReadPrefixAllowed", prefix: "fo", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "fo", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "for", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "for", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionReadAllowed", prefix: "foo", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionWriteAllowed", prefix: "foo", check: checkAllowIntentionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "foot", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "foot", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "foot2", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "foot2", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "food", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "food", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionReadDenied", prefix: "football", check: checkDenyIntentionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IntentionWriteDenied", prefix: "football", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},

				{name: "SessionReadPrefixAllowed", prefix: "fo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "fo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "for", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "for", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionReadAllowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionWriteAllowed", prefix: "foo", check: checkAllowSessionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "foot", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "foot", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "foot2", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "foot2", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "food", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "food", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionReadDenied", prefix: "football", check: checkDenySessionRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "SessionWriteDenied", prefix: "football", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
			},
		},
		// This tests that when an exact match namespace and its set of rules do not make a decision on whether
		// to allow or deny access, then we fallback to checking the most specific namespace prefix rule set
		"Namespace Prefix Fallback": aclTest{
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							// namespace read-empty is defined with an empty rule set. All decisions should be rendered
							// by the prefix rule for "read".
							Namespace: "read-empty",
						},
						&NamespaceRule{
							// namespace write-empty is defined with an empty rule set. All decision should be rendered
							// by the prefix rule for "write".
							Namespace: "write-empty",
						},
						&NamespaceRule{
							// namespace deny-empty is defined with an empty rule set. All decision should be rendered
							// by the prefix rule for "deny".
							Namespace: "deny-empty",
						},
						&NamespaceRule{
							// These rules are meant to show that deny rules in an exact match namespace take precedence
							// over read rules in a prefix (privileged shedding)
							Namespace: "read-deny",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								NodePrefixes: []*NodeRule{
									&NodeRule{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "",
										Policy: PolicyDeny,
									},
								},
							},
						},
						&NamespaceRule{
							// These rules are meant to show that read rules in an exact match namespace take precedence
							// over write rules in a prefix (privileged shedding)
							Namespace: "write-read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
						&NamespaceRule{
							// These rules are meant to show that read rules in an exact match namespace take precedence
							// over deny rules in a prefix
							Namespace: "deny-read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								NodePrefixes: []*NodeRule{
									&NodeRule{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					NamespacePrefixes: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								NodePrefixes: []*NodeRule{
									&NodeRule{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
						&NamespaceRule{
							Namespace: "write",
							PolicyRules: PolicyRules{
								ACL: PolicyWrite,
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:   "",
										Policy: PolicyWrite,
									},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "",
										Policy: PolicyWrite,
									},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "",
										Policy: PolicyWrite,
									},
								},
							},
						},
						&NamespaceRule{
							Namespace: "deny",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								ServicePrefixes: []*ServiceRule{
									&ServiceRule{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								NodePrefixes: []*NodeRule{
									&NodeRule{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									&KeyRule{
										Prefix: "",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									&SessionRule{
										Node:   "",
										Policy: PolicyDeny,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "read-empty.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.node:read.allowed", prefix: "foo", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.node:write.default", prefix: "foo", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},

				{name: "write-empty.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.acl:write.allowed", prefix: "foo", check: checkAllowACLWrite, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.service:write.allowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.key:write.allowed", prefix: "foo", check: checkAllowKeyWrite, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.session:write.allowed", prefix: "foo", check: checkAllowSessionWrite, entCtx: &AuthorizerContext{Namespace: "write-empty"}},

				{name: "deny-empty.acl:read.denied", prefix: "foo", check: checkDenyACLRead, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.node:read.denied", prefix: "foo", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.node:write.default", prefix: "foo", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.service:read.denied", prefix: "foo", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},

				{name: "read-deny.acl:read.denied", prefix: "foo", check: checkDenyACLRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.node:read.denied", prefix: "foo", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.node:write.default", prefix: "foo", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.service:read.denied", prefix: "foo", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},

				{name: "write-read.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "write-read"}},

				{name: "deny-read.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.node:read.allowed", prefix: "foo", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.node:write.default", prefix: "foo", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "deny-read"}},

				{name: "read-prefix.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.node:read.allowed", prefix: "foo", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.node:write.default", prefix: "foo", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},

				{name: "write-prefix.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.acl:write.allowed", prefix: "foo", check: checkAllowACLWrite, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.service:write.allowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.key:write.allowed", prefix: "foo", check: checkAllowKeyWrite, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.session:write.allowed", prefix: "foo", check: checkAllowSessionWrite, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},

				{name: "deny-prefix.acl:read.denied", prefix: "foo", check: checkDenyACLRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.node:read.denied", prefix: "foo", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.node:write.default", prefix: "foo", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.service:read.denied", prefix: "foo", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
			},
		},
	}

	for name, tcase := range cases {
		name := name
		tcase := tcase
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, check := range tcase.checks {
				checkName := check.name
				if check.prefix != "" {
					checkName = fmt.Sprintf("%s.Prefix(%s)", checkName, check.prefix)
				}
				t.Run(checkName, func(t *testing.T) {
					check := check
					t.Parallel()

					logger := testutil.Logger(t)
					evaluator := sentinel.New(logger)
					defer evaluator.Close()
					entConf := &Config{
						EnterpriseConfig: EnterpriseConfig{
							DefaultNamespaceName: "default",
							Sentinel:             evaluator,
						},
					}

					// Ideally we would only create this once and execute all the checks on it.
					// However then the sentinel evaluator wont be using the right testing.T and
					// will emit logs at the parent level. This will take marginally more time
					// but make debugging tests easier.
					authz, err := NewPolicyAuthorizer([]*Policy{tcase.policy}, entConf)
					require.NoError(t, err)

					check.check(t, authz, check.prefix, check.entCtx)
				})
			}
		})

	}
}

// test authorizer
type anyAllAuthorizer struct {
	access AccessLevel
	staticAuthorizer
}

func (authz *anyAllAuthorizer) IntentionRead(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	return enforce(authz.access, AccessRead)
}

func (authz *anyAllAuthorizer) IntentionWrite(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	return enforce(authz.access, AccessWrite)
}

func (authz *anyAllAuthorizer) NodeRead(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	return enforce(authz.access, AccessRead)
}

func (authz *anyAllAuthorizer) NodeWrite(prefix string, ctx *AuthorizerContext) EnforcementDecision {
	return enforce(authz.access, AccessWrite)
}

func TestAnyAllowedEnt(t *testing.T) {
	t.Parallel()

	type radixInsertion struct {
		segment string
		value   *namespaceAuthorizerRadixLeaf
	}

	type testCase struct {
		insertions []radixInsertion

		readEnforcement  EnforcementDecision
		writeEnforcement EnforcementDecision
	}

	denyAuthz := &anyAllAuthorizer{
		access: AccessDeny,
		staticAuthorizer: staticAuthorizer{
			allowManage:  false,
			defaultAllow: false,
		},
	}

	readAuthz := &anyAllAuthorizer{
		access: AccessRead,
		staticAuthorizer: staticAuthorizer{
			allowManage:  false,
			defaultAllow: true,
		},
	}

	writeAuthz := &anyAllAuthorizer{
		access: AccessWrite,
		staticAuthorizer: staticAuthorizer{
			allowManage:  false,
			defaultAllow: true,
		},
	}

	cases := map[string]testCase{
		"no-rules-default": testCase{
			readEnforcement:  Default,
			writeEnforcement: Default,
		},
		"prefix-write-allowed": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				// this shouldn't affect whether anyAllowed returns things are allowed
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-read-allowed": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-write-prefix": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-deny-other-write-exact": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-deny-other-read-prefix": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-read-exact": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-deny-prefix": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-deny-exact": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
	}

	intentionRead := func(authz Authorizer) EnforcementDecision {
		return authz.IntentionRead("*", nil)
	}
	intentionWrite := func(authz Authorizer) EnforcementDecision {
		return authz.IntentionWrite("*", nil)
	}
	nodeRead := func(authz Authorizer) EnforcementDecision {
		return authz.NodeRead("*", nil)
	}
	nodeWrite := func(authz Authorizer) EnforcementDecision {
		return authz.NodeWrite("*", nil)
	}
	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			tree := radix.New()

			for _, insertion := range tcase.insertions {
				tree.Insert(insertion.segment, insertion.value)
			}

			authz := &namespaceAuthorizer{
				namespaces: tree,
			}

			require.Equal(t, tcase.readEnforcement, authz.anyAllowed(nodeRead))
			require.Equal(t, tcase.readEnforcement, authz.anyAllowed(intentionRead))
			require.Equal(t, tcase.writeEnforcement, authz.anyAllowed(nodeWrite))
			require.Equal(t, tcase.writeEnforcement, authz.anyAllowed(intentionWrite))
		})
	}
}

func TestAllAllowedEnt(t *testing.T) {
	t.Parallel()

	type radixInsertion struct {
		segment string
		value   *namespaceAuthorizerRadixLeaf
	}

	type testCase struct {
		insertions []radixInsertion

		readEnforcement  EnforcementDecision
		writeEnforcement EnforcementDecision
	}

	denyAuthz := &anyAllAuthorizer{
		access: AccessDeny,
		staticAuthorizer: staticAuthorizer{
			allowManage:  false,
			defaultAllow: false,
		},
	}

	readAuthz := &anyAllAuthorizer{
		access: AccessRead,
		staticAuthorizer: staticAuthorizer{
			allowManage:  false,
			defaultAllow: true,
		},
	}

	writeAuthz := &anyAllAuthorizer{
		access: AccessWrite,
		staticAuthorizer: staticAuthorizer{
			allowManage:  false,
			defaultAllow: true,
		},
	}

	cases := map[string]testCase{
		"no-rules-default": testCase{
			readEnforcement:  Default,
			writeEnforcement: Default,
		},
		"prefix-write-allowed": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-read-allowed": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-write-prefix": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-allow-other-write-exact": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-allow-other-read-prefix": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-read-exact": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-deny-prefix": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-deny-exact": testCase{
			insertions: []radixInsertion{
				radixInsertion{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				radixInsertion{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
	}

	intentionRead := func(authz Authorizer) EnforcementDecision {
		return authz.IntentionRead("*", nil)
	}
	intentionWrite := func(authz Authorizer) EnforcementDecision {
		return authz.IntentionWrite("*", nil)
	}
	nodeRead := func(authz Authorizer) EnforcementDecision {
		return authz.NodeRead("*", nil)
	}
	nodeWrite := func(authz Authorizer) EnforcementDecision {
		return authz.NodeWrite("*", nil)
	}
	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			tree := radix.New()

			for _, insertion := range tcase.insertions {
				tree.Insert(insertion.segment, insertion.value)
			}

			authz := &namespaceAuthorizer{
				namespaces: tree,
			}

			require.Equal(t, tcase.readEnforcement, authz.allAllowed(intentionRead))
			require.Equal(t, tcase.readEnforcement, authz.allAllowed(nodeRead))
			require.Equal(t, tcase.writeEnforcement, authz.allAllowed(intentionWrite))
			require.Equal(t, tcase.writeEnforcement, authz.allAllowed(nodeWrite))
		})
	}
}
