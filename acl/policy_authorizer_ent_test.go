//go:build consulent

package acl

import (
	"fmt"
	"testing"

	"github.com/armon/go-radix"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
)

// Note that many of the policy authorizer tests still live in acl_test.go. These utilize a default policy or layer
// up multiple authorizers just like before the latest overhaul of the ACL package. To reduce the code diff and to
// ensure compatibility from version to version those tests have been only minimally altered. The tests in this
// file are specific to the newer functionality.
func TestPolicyAuthorizerEnt(t *testing.T) {
	type aclCheck struct {
		name   string
		prefix string
		check  func(t *testing.T, authz Authorizer, prefix string, entCtx *AuthorizerContext)
		entCtx *AuthorizerContext
	}

	type aclTest struct {
		policy     *Policy
		configFunc func(*Config)
		checks     []aclCheck
	}

	run := func(t *testing.T, tcase aclTest) {
		for _, check := range tcase.checks {
			checkName := check.name
			if check.prefix != "" {
				checkName = fmt.Sprintf("%s.Prefix(%s)", checkName, check.prefix)
			}
			t.Run(checkName, func(t *testing.T) {
				check := check

				logger := testutil.Logger(t)
				evaluator := sentinel.New(logger)
				defer evaluator.Close()
				entConf := &Config{
					EnterpriseConfig: EnterpriseConfig{
						DefaultNamespaceName: "default",
						DefaultPartitionName: "default",
						Sentinel:             evaluator,
					},
				}

				if tcase.configFunc != nil {
					tcase.configFunc(entConf)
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
	}

	cases := map[string]aclTest{
		// This test ensures that if the policy doesn't define a rule then the policy authorizer will
		// return no concrete enforcement decision. This allows deferring to some defaults in another
		// authorizer including usage of a default overall policy of "deny"
		"Defaults": {
			policy: &Policy{},
			checks: []aclCheck{
				{name: "DefaultNamespaceRead", prefix: "foo", check: checkDefaultNamespaceRead},
				{name: "DefaultNamespaceWrite", prefix: "foo", check: checkDefaultNamespaceWrite},
			},
		},
		// The next batch of "Namespace Read - *" tests are meant to ensure that granting read
		// access on any resource within a namespace will also grant namespace:read on the
		// namespace itself.
		"Namespace Read - Operator": {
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
		"Namespace Read - Agent": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					Agents: []*AgentRule{
						{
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
		"Namespace Read - Agent Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					AgentPrefixes: []*AgentRule{
						{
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
		"Namespace Read - Event": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					Events: []*EventRule{
						{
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
		"Namespace Read - Event Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					EventPrefixes: []*EventRule{
						{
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
		"Namespace Read - Identity Exact": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					Identities: []*IdentityRule{
						{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Identities: []*IdentityRule{
									{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										Identities: []*IdentityRule{
											{
												Name:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
				{name: "DefaultIdentityWriteAny", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Namespace: "*"}},
				{name: "DefaultIdentityWriteAnySpecificPartition", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "*"}},
				{name: "DefaultIdentityWriteAnySpecificPartitionAndNamespace", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "bar"}},
				{name: "DefaultIdentityWriteAnySpecificNamespace", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Namespace: "bar"}},
			},
		},
		"Namespace Read - Identity Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					IdentityPrefixes: []*IdentityRule{
						{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										IdentityPrefixes: []*IdentityRule{
											{
												Name:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
				{name: "DefaultIdentityWriteAny", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Namespace: "*"}},
				{name: "DefaultIdentityWriteAnySpecificPartition", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "*"}},
				{name: "DefaultIdentityWriteAnySpecificPartitionAndNamespace", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "bar"}},
				{name: "DefaultIdentityWriteAnySpecificNamespace", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Namespace: "bar"}},
			},
		},
		"Namespace Read - PreparedQuery": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					PreparedQueries: []*PreparedQueryRule{
						{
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
		"Namespace Read - PreparedQuery Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					PreparedQueryPrefixes: []*PreparedQueryRule{
						{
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
		"Namespace Read - Keyring": {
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
		"Namespace Read - ACL": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					ACL: PolicyRead,
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										ACL: PolicyRead,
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
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Node Exact": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					Nodes: []*NodeRule{
						{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Nodes: []*NodeRule{
									{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										Nodes: []*NodeRule{
											{
												Name:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Node Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					NodePrefixes: []*NodeRule{
						{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{
									{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										NodePrefixes: []*NodeRule{
											{
												Name:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Service Exact": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					Services: []*ServiceRule{
						{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										Services: []*ServiceRule{
											{
												Name:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
				{name: "DefaultServiceWriteAny", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "*"}},
				{name: "DefaultServiceWriteAnySpecificPartition", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "*"}},
				{name: "DefaultServiceWriteAnySpecificPartitionAndNamespace", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "bar"}},
				{name: "DefaultServiceWriteAnySpecificNamespace", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "bar"}},
			},
		},
		"Namespace Read - Service Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					ServicePrefixes: []*ServiceRule{
						{
							Name:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
				{name: "DefaultServiceWriteAny", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "*"}},
				{name: "DefaultServiceWriteAnySpecificPartition", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "*"}},
				{name: "DefaultServiceWriteAnySpecificPartitionAndNamespace", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "bar"}},
				{name: "DefaultServiceWriteAnySpecificNamespace", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "bar"}},
			},
		},
		"Namespace Read - Key Exact": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					Keys: []*KeyRule{
						{
							Prefix: "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Keys: []*KeyRule{
									{
										Prefix: "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										Keys: []*KeyRule{
											{
												Prefix: "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Key Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					KeyPrefixes: []*KeyRule{
						{
							Prefix: "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										KeyPrefixes: []*KeyRule{
											{
												Prefix: "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Session Exact": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					Sessions: []*SessionRule{
						{
							Node:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								Sessions: []*SessionRule{
									{
										Node:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										Sessions: []*SessionRule{
											{
												Node:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		"Namespace Read - Session Prefix": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					SessionPrefixes: []*SessionRule{
						{
							Node:   "bar",
							Policy: PolicyRead,
						},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								SessionPrefixes: []*SessionRule{
									{
										Node:   "bar",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										SessionPrefixes: []*SessionRule{
											{
												Node:   "asdf",
												Policy: PolicyRead,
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
				{name: "AllowNamespaceRead", prefix: "default", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceRead", prefix: "foo", check: checkAllowNamespaceRead},
				{name: "AllowNamespaceReadInPartition", prefix: "bar", check: checkAllowNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "baz", check: checkDefaultNamespaceRead},
			},
		},
		// This test is designed to ensure that in the presence of any rule type we only allow
		// namespace read if any of those rules are read. In particular this test creates a policy
		// with all rules in both a default and non-default namespace and ensures that the
		// authorizer will deny namespace:read
		"Namespace Read Denied": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					ACL:      PolicyDeny,
					Keyring:  PolicyDeny,
					Operator: PolicyDeny,
					Mesh:     PolicyDeny,
					Peering:  PolicyDeny,
					Agents: []*AgentRule{
						{Node: "bar", Policy: PolicyDeny},
					},
					AgentPrefixes: []*AgentRule{
						{Node: "bar", Policy: PolicyDeny},
					},
					Identities: []*IdentityRule{
						{Name: "bar", Policy: PolicyDeny},
					},
					IdentityPrefixes: []*IdentityRule{
						{Name: "bar", Policy: PolicyDeny},
					},
					Keys: []*KeyRule{
						{Prefix: "bar", Policy: PolicyDeny},
					},
					KeyPrefixes: []*KeyRule{
						{Prefix: "bar", Policy: PolicyDeny},
					},
					Nodes: []*NodeRule{
						{Name: "bar", Policy: PolicyDeny},
					},
					NodePrefixes: []*NodeRule{
						{Name: "bar", Policy: PolicyDeny},
					},
					Services: []*ServiceRule{
						{Name: "bar", Policy: PolicyDeny},
					},
					ServicePrefixes: []*ServiceRule{
						{Name: "bar", Policy: PolicyDeny},
					},
					Events: []*EventRule{
						{Event: "bar", Policy: PolicyDeny},
					},
					EventPrefixes: []*EventRule{
						{Event: "bar", Policy: PolicyDeny},
					},
					PreparedQueries: []*PreparedQueryRule{
						{Prefix: "bar", Policy: PolicyDeny},
					},
					PreparedQueryPrefixes: []*PreparedQueryRule{
						{Prefix: "bar", Policy: PolicyDeny},
					},
					Sessions: []*SessionRule{
						{Node: "bar", Policy: PolicyDeny},
					},
					SessionPrefixes: []*SessionRule{
						{Node: "bar", Policy: PolicyDeny},
					},
				},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								Identities: []*IdentityRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								IdentityPrefixes: []*IdentityRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								Keys: []*KeyRule{
									{Prefix: "bar", Policy: PolicyDeny},
								},
								KeyPrefixes: []*KeyRule{
									{Prefix: "bar", Policy: PolicyDeny},
								},
								Nodes: []*NodeRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								NodePrefixes: []*NodeRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								Services: []*ServiceRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								ServicePrefixes: []*ServiceRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								Sessions: []*SessionRule{
									{Node: "bar", Policy: PolicyDeny},
								},
								SessionPrefixes: []*SessionRule{
									{Node: "bar", Policy: PolicyDeny},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							PolicyRules: PolicyRules{
								ACL:      PolicyDeny,
								Keyring:  PolicyDeny,
								Operator: PolicyDeny,
								Mesh:     PolicyDeny,
								Peering:  PolicyDeny,
								Agents: []*AgentRule{
									{Node: "bar", Policy: PolicyDeny},
								},
								AgentPrefixes: []*AgentRule{
									{Node: "bar", Policy: PolicyDeny},
								},
								Identities: []*IdentityRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								IdentityPrefixes: []*IdentityRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								Keys: []*KeyRule{
									{Prefix: "bar", Policy: PolicyDeny},
								},
								KeyPrefixes: []*KeyRule{
									{Prefix: "bar", Policy: PolicyDeny},
								},
								Nodes: []*NodeRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								NodePrefixes: []*NodeRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								Services: []*ServiceRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								ServicePrefixes: []*ServiceRule{
									{Name: "bar", Policy: PolicyDeny},
								},
								Events: []*EventRule{
									{Event: "bar", Policy: PolicyDeny},
								},
								EventPrefixes: []*EventRule{
									{Event: "bar", Policy: PolicyDeny},
								},
								PreparedQueries: []*PreparedQueryRule{
									{Prefix: "bar", Policy: PolicyDeny},
								},
								PreparedQueryPrefixes: []*PreparedQueryRule{
									{Prefix: "bar", Policy: PolicyDeny},
								},
								Sessions: []*SessionRule{
									{Node: "bar", Policy: PolicyDeny},
								},
								SessionPrefixes: []*SessionRule{
									{Node: "bar", Policy: PolicyDeny},
								},
							},
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										ACL: PolicyDeny,
										Keys: []*KeyRule{
											{Prefix: "bar", Policy: PolicyDeny},
										},
										Identities: []*IdentityRule{
											{Name: "bar", Policy: PolicyDeny},
										},
										IdentityPrefixes: []*IdentityRule{
											{Name: "bar", Policy: PolicyDeny},
										},
										KeyPrefixes: []*KeyRule{
											{Prefix: "bar", Policy: PolicyDeny},
										},
										Nodes: []*NodeRule{
											{Name: "bar", Policy: PolicyDeny},
										},
										NodePrefixes: []*NodeRule{
											{Name: "bar", Policy: PolicyDeny},
										},
										Services: []*ServiceRule{
											{Name: "bar", Policy: PolicyDeny},
										},
										ServicePrefixes: []*ServiceRule{
											{Name: "bar", Policy: PolicyDeny},
										},
										Sessions: []*SessionRule{
											{Node: "bar", Policy: PolicyDeny},
										},
										SessionPrefixes: []*SessionRule{
											{Node: "bar", Policy: PolicyDeny},
										},
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				{name: "DenyNamespaceRead", prefix: "foo", check: checkDenyNamespaceRead},
				{name: "DenyNamespaceReadInPartition", prefix: "bar", check: checkDenyNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultNamespaceRead", prefix: "default", check: checkDenyNamespaceRead},
				{name: "DefaultNamespaceReadInPartition", prefix: "default", check: checkDenyNamespaceRead, entCtx: &AuthorizerContext{Partition: "alpha"}},
				{name: "DefaultServiceWriteAny", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "*"}},
				{name: "DefaultServiceWriteAnySpecificPartition", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "*"}},
				{name: "DefaultServiceWriteAnySpecificPartitionAndNamespace", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "bar"}},
				{name: "DefaultServiceWriteAnyPartitionAnyAndSpecificNamespace", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "foo"}},
				{name: "DefaultIdentityWriteAny", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "*"}},
				{name: "DefaultIdentityWriteAnySpecificPartition", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "*"}},
				{name: "DefaultIdentityWriteAnySpecificPartitionAndNamespace", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "bar"}},
				{name: "DefaultIdentityWriteAnyPartitionAnyAndSpecificNamespace", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "foo"}},
			},
		},
		// Test that Sentinel execution works both on unnamespaced rules and namespaced rules
		"Sentinel": {
			policy: &Policy{
				PolicyRules: PolicyRules{
					KeyPrefixes: []*KeyRule{
						{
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
						{
							Namespace: "test",
							PolicyRules: PolicyRules{
								KeyPrefixes: []*KeyRule{
									{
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
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							PolicyRules: PolicyRules{
								KeyPrefixes: []*KeyRule{
									{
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
							Namespaces: []*NamespaceRule{
								{
									Namespace: "test2",
									PolicyRules: PolicyRules{
										KeyPrefixes: []*KeyRule{
											{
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
				{
					name:   "DefaultNamespaceInPartitionSentinelAllow",
					prefix: "foo",
					check:  checkAllowKeyWrite,
					entCtx: &AuthorizerContext{
						Partition: "alpha",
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
					name:   "DefaultNamespaceInPartitionSentinelDeny",
					prefix: "foo",
					check:  checkDenyKeyWrite,
					entCtx: &AuthorizerContext{
						Partition: "alpha",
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
					name:   "ExplicitNamespaceInPartitionSentinelAllow",
					prefix: "foo",
					check:  checkAllowKeyWrite,
					entCtx: &AuthorizerContext{
						Partition: "alpha",
						Namespace: "test2",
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
					name:   "ExplicitNamespaceInPartitionSentinelDeny",
					prefix: "foo",
					check:  checkDenyKeyWrite,
					entCtx: &AuthorizerContext{
						Partition: "alpha",
						Namespace: "test2",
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
		"Prefer Exact Matches": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foot",
							PolicyRules: PolicyRules{
								ACL: PolicyWrite,
								Identities: []*IdentityRule{
									{
										Name:       "foo",
										Policy:     PolicyWrite,
										Intentions: PolicyWrite,
									},
									{
										Name:   "football",
										Policy: PolicyDeny,
									},
								},
								IdentityPrefixes: []*IdentityRule{
									{
										Name:       "foot",
										Policy:     PolicyRead,
										Intentions: PolicyRead,
									},
									{
										Name:       "fo",
										Policy:     PolicyRead,
										Intentions: PolicyRead,
									},
								},
								Keys: []*KeyRule{
									{
										Prefix: "foo",
										Policy: PolicyWrite,
									},
									{
										Prefix: "football",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "foot",
										Policy: PolicyRead,
									},
									{
										Prefix: "fo",
										Policy: PolicyRead,
									},
								},
								Nodes: []*NodeRule{
									{
										Name:   "ab",
										Policy: PolicyDeny,
									},
									{
										Name:   "ba",
										Policy: PolicyRead,
									},
									// rigging the system here. validation during parsing would
									// not allow this rule to be created but we want to verify
									// that even if somehow that were broken we still do not
									// allow write access to nodes within a namespace
									{
										Name:   "invalid",
										Policy: PolicyWrite,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "a",
										Policy: PolicyRead,
									},
									{
										Name:   "b",
										Policy: PolicyDeny,
									},
								},
								Services: []*ServiceRule{
									{
										Name:       "foo",
										Policy:     PolicyWrite,
										Intentions: PolicyWrite,
									},
									{
										Name:   "football",
										Policy: PolicyDeny,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:       "foot",
										Policy:     PolicyRead,
										Intentions: PolicyRead,
									},
									{
										Name:       "fo",
										Policy:     PolicyRead,
										Intentions: PolicyRead,
									},
								},
								Sessions: []*SessionRule{
									{
										Node:   "foo",
										Policy: PolicyWrite,
									},
									{
										Node:   "football",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "foot",
										Policy: PolicyRead,
									},
									{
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
				{name: "IdentityReadPrefixAllowed", prefix: "fo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "fo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "for", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "for", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityReadAllowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWriteAllowed", prefix: "foo", check: checkAllowIdentityWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "foot", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "foot", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "foot2", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "foot2", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "food", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "food", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityReadDenied", prefix: "football", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWriteDenied", prefix: "football", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWriteAnyAllowed", prefix: "", check: checkAllowIdentityWriteAny, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "IdentityWriteAnyAllowedWildcard", prefix: "", check: checkAllowIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "*"}},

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
				{name: "ServiceWriteAnyAllowed", prefix: "", check: checkAllowServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "foot"}},
				{name: "ServiceWriteAnyAllowedWildcard", prefix: "", check: checkAllowServiceWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "*"}},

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
		"Namespace Prefix Fallback": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							// namespace read-empty is defined with an empty rule set. All decisions should be rendered
							// by the prefix rule for "read".
							Namespace: "read-empty",
						},
						{
							// namespace write-empty is defined with an empty rule set. All decision should be rendered
							// by the prefix rule for "write".
							Namespace: "write-empty",
						},
						{
							// namespace deny-empty is defined with an empty rule set. All decision should be rendered
							// by the prefix rule for "deny".
							Namespace: "deny-empty",
						},
						{
							// These rules are meant to show that deny rules in an exact match namespace take precedence
							// over read rules in a prefix (privileged shedding)
							Namespace: "read-deny",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyDeny,
									},
								},
							},
						},
						{
							// These rules are meant to show that read rules in an exact match namespace take precedence
							// over write rules in a prefix (privileged shedding)
							Namespace: "write-read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
						{
							// These rules are meant to show that read rules in an exact match namespace take precedence
							// over deny rules in a prefix
							Namespace: "deny-read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					NamespacePrefixes: []*NamespaceRule{
						{
							Namespace: "read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
						{
							Namespace: "write",
							PolicyRules: PolicyRules{
								ACL: PolicyWrite,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyWrite,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyWrite,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyWrite,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyWrite,
									},
								},
							},
						},
						{
							Namespace: "deny",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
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
				{name: "read-empty.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "read-empty"}},
				{name: "read-empty.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "read-empty"}},

				{name: "write-empty.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.acl:write.allowed", prefix: "foo", check: checkAllowACLWrite, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.service:write.allowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
				{name: "write-empty.identity:write.allowed", prefix: "foo", check: checkAllowIdentityWrite, entCtx: &AuthorizerContext{Namespace: "write-empty"}},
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
				{name: "deny-empty.identity:read.denied", prefix: "foo", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
				{name: "deny-empty.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "deny-empty"}},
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
				{name: "read-deny.identity:read.denied", prefix: "foo", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Namespace: "read-deny"}},
				{name: "read-deny.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "read-deny"}},

				{name: "write-read.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "write-read"}},
				{name: "write-read.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "write-read"}},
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
				{name: "deny-read.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
				{name: "deny-read.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "deny-read"}},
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
				{name: "read-prefix.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},
				{name: "read-prefix.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "read-prefix"}},

				{name: "write-prefix.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.acl:write.allowed", prefix: "foo", check: checkAllowACLWrite, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.service:write.allowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
				{name: "write-prefix.identity:write.allowed", prefix: "foo", check: checkAllowIdentityWrite, entCtx: &AuthorizerContext{Namespace: "write-prefix"}},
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
				{name: "deny-prefix.identity:read.denied", prefix: "foo", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
				{name: "deny-prefix.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Namespace: "deny-prefix"}},
			},
		},
		"Partition - Prefer Exact Matches": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							// Define some partition-level rules, so we can override them down below at the namespace
							// level and make sure those more specific rules are applied.
							PolicyRules: PolicyRules{
								ACL: PolicyWrite,
								Identities: []*IdentityRule{
									{
										Name:       "foo",
										Policy:     PolicyDeny,
										Intentions: PolicyDeny,
									},
									{
										Name:   "football",
										Policy: PolicyRead,
									},
								},
								IdentityPrefixes: []*IdentityRule{
									{
										Name:       "foot",
										Policy:     PolicyDeny,
										Intentions: PolicyDeny,
									},
									{
										Name:       "fo",
										Policy:     PolicyDeny,
										Intentions: PolicyDeny,
									},
								},
								Keys: []*KeyRule{
									{
										Prefix: "foo",
										Policy: PolicyDeny,
									},
									{
										Prefix: "football",
										Policy: PolicyWrite,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "foot",
										Policy: PolicyDeny,
									},
									{
										Prefix: "fo",
										Policy: PolicyDeny,
									},
								},
								Nodes: []*NodeRule{
									{
										Name:   "ab",
										Policy: PolicyRead,
									},
									{
										Name:   "ba",
										Policy: PolicyDeny,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "a",
										Policy: PolicyDeny,
									},
									{
										Name:   "b",
										Policy: PolicyRead,
									},
								},
								Services: []*ServiceRule{
									{
										Name:       "foo",
										Policy:     PolicyDeny,
										Intentions: PolicyDeny,
									},
									{
										Name:   "football",
										Policy: PolicyRead,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:       "foot",
										Policy:     PolicyDeny,
										Intentions: PolicyDeny,
									},
									{
										Name:       "fo",
										Policy:     PolicyDeny,
										Intentions: PolicyDeny,
									},
								},
								Sessions: []*SessionRule{
									{
										Node:   "foo",
										Policy: PolicyDeny,
									},
									{
										Node:   "football",
										Policy: PolicyWrite,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "foot",
										Policy: PolicyDeny,
									},
									{
										Node:   "fo",
										Policy: PolicyDeny,
									},
								},
							},
							Namespaces: []*NamespaceRule{
								{
									Namespace: "foot",
									PolicyRules: PolicyRules{
										ACL: PolicyWrite,
										Identities: []*IdentityRule{
											{
												Name:       "foo",
												Policy:     PolicyWrite,
												Intentions: PolicyWrite,
											},
											{
												Name:   "football",
												Policy: PolicyDeny,
											},
										},
										IdentityPrefixes: []*IdentityRule{
											{
												Name:       "foot",
												Policy:     PolicyRead,
												Intentions: PolicyRead,
											},
											{
												Name:       "fo",
												Policy:     PolicyRead,
												Intentions: PolicyRead,
											},
										},
										Keys: []*KeyRule{
											{
												Prefix: "foo",
												Policy: PolicyWrite,
											},
											{
												Prefix: "football",
												Policy: PolicyDeny,
											},
										},
										KeyPrefixes: []*KeyRule{
											{
												Prefix: "foot",
												Policy: PolicyRead,
											},
											{
												Prefix: "fo",
												Policy: PolicyRead,
											},
										},
										Nodes: []*NodeRule{
											{
												Name:   "ab",
												Policy: PolicyDeny,
											},
											{
												Name:   "ba",
												Policy: PolicyRead,
											},
											// rigging the system here. validation during parsing would
											// not allow this rule to be created but we want to verify
											// that even if somehow that were broken we still do not
											// allow write access to nodes within a namespace
											{
												Name:   "invalid",
												Policy: PolicyWrite,
											},
										},
										NodePrefixes: []*NodeRule{
											{
												Name:   "a",
												Policy: PolicyRead,
											},
											{
												Name:   "b",
												Policy: PolicyDeny,
											},
										},
										Services: []*ServiceRule{
											{
												Name:       "foo",
												Policy:     PolicyWrite,
												Intentions: PolicyWrite,
											},
											{
												Name:   "football",
												Policy: PolicyDeny,
											},
										},
										ServicePrefixes: []*ServiceRule{
											{
												Name:       "foot",
												Policy:     PolicyRead,
												Intentions: PolicyRead,
											},
											{
												Name:       "fo",
												Policy:     PolicyRead,
												Intentions: PolicyRead,
											},
										},
										Sessions: []*SessionRule{
											{
												Node:   "foo",
												Policy: PolicyWrite,
											},
											{
												Node:   "football",
												Policy: PolicyDeny,
											},
										},
										SessionPrefixes: []*SessionRule{
											{
												Node:   "foot",
												Policy: PolicyRead,
											},
											{
												Node:   "fo",
												Policy: PolicyRead,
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
				// Check permissions within the specific partition/namespace pair
				{name: "IdentityReadPrefixAllowed", prefix: "fo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "fo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "for", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "for", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityReadAllowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWriteAllowed", prefix: "foo", check: checkAllowIdentityWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "foot", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "foot", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "foot2", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "foot2", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityReadPrefixAllowed", prefix: "food", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWritePrefixDenied", prefix: "food", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityReadDenied", prefix: "football", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWriteDenied", prefix: "football", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWriteAnyAllowed", prefix: "", check: checkAllowIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IdentityWriteAnyAllowedWildcardPartitionAndNamespace", prefix: "", check: checkAllowIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "*"}},
				{name: "IdentityWriteAnyDefaultPartitionAndNamepace", prefix: "", check: checkDefaultIdentityWriteAny},
				{name: "IdentityWriteAnyDefaultOtherPartition", prefix: "", check: checkDefaultIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "beta", Namespace: "*"}},

				{name: "KeyReadPrefixAllowed", prefix: "fo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "fo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "for", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "for", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyReadAllowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyWriteAllowed", prefix: "foo", check: checkAllowKeyWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "foot", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "foot", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "foot2", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "foot2", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyReadPrefixAllowed", prefix: "food", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyWritePrefixDenied", prefix: "food", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyReadDenied", prefix: "football", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "KeyWriteDenied", prefix: "football", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},

				{name: "NodeWriteDefault", prefix: "invalid", check: checkDefaultNodeWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "NodeReadPrefixAllowed", prefix: "aa", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "NodeReadPrefixDenied", prefix: "bb", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "NodeReadAllowed", prefix: "ba", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "NodeReadDenied", prefix: "ab", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},

				{name: "ServiceReadPrefixAllowed", prefix: "fo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "fo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "for", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "for", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceReadAllowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWriteAllowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "foot", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "foot", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "foot2", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "foot2", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceReadPrefixAllowed", prefix: "food", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWritePrefixDenied", prefix: "food", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceReadDenied", prefix: "football", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWriteDenied", prefix: "football", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWriteAnyAllowed", prefix: "", check: checkAllowServiceWriteAny, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "ServiceWriteAnyAllowedWildcardPartitionAndNamespace", prefix: "", check: checkAllowServiceWriteAny, entCtx: &AuthorizerContext{Partition: "*", Namespace: "*"}},
				{name: "ServiceWriteAnyDefaultPartitionAndNamepace", prefix: "", check: checkDefaultServiceWriteAny},
				{name: "ServiceWriteAnyDefaultOtherPartition", prefix: "", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Partition: "beta", Namespace: "*"}},

				{name: "IntentionReadPrefixAllowed", prefix: "fo", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "fo", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "for", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "for", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionReadAllowed", prefix: "foo", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionWriteAllowed", prefix: "foo", check: checkAllowIntentionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "foot", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "foot", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "foot2", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "foot2", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionReadPrefixAllowed", prefix: "food", check: checkAllowIntentionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionWritePrefixDenied", prefix: "food", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionReadDenied", prefix: "football", check: checkDenyIntentionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "IntentionWriteDenied", prefix: "football", check: checkDenyIntentionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},

				{name: "SessionReadPrefixAllowed", prefix: "fo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "fo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "for", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "for", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionReadAllowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionWriteAllowed", prefix: "foo", check: checkAllowSessionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "foot", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "foot", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "foot2", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "foot2", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionReadPrefixAllowed", prefix: "food", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionWritePrefixDenied", prefix: "food", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionReadDenied", prefix: "football", check: checkDenySessionRead, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
				{name: "SessionWriteDenied", prefix: "football", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "alpha", Namespace: "foot"}},
			},
		},
		// This tests that when an exact match partition and its set of rules do not make a decision on whether
		// to allow or deny access, then we fallback to checking the most specific partition prefix rule set
		"Partition Prefix Fallback": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							// partition read-empty is defined with an empty rule set. All decisions should be rendered
							// by the prefix rule for "read".
							Partition: "read-empty",
						},
						{
							// partition write-empty is defined with an empty rule set. All decision should be rendered
							// by the prefix rule for "write".
							Partition: "write-empty",
						},
						{
							// partition deny-empty is defined with an empty rule set. All decision should be rendered
							// by the prefix rule for "deny".
							Partition: "deny-empty",
						},
						{
							// These rules are meant to show that deny rules in an exact match partition take precedence
							// over read rules in a prefix (privileged shedding)
							Partition: "read-deny",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyDeny,
									},
								},
							},
						},
						{
							// These rules are meant to show that read rules in an exact match partition take precedence
							// over write rules in a prefix (privileged shedding)
							Partition: "write-read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
						{
							// These rules are meant to show that read rules in an exact match partition take precedence
							// over deny rules in a prefix
							Partition: "deny-read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "read",
							PolicyRules: PolicyRules{
								ACL: PolicyRead,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyRead,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
						{
							Partition: "write",
							PolicyRules: PolicyRules{
								ACL: PolicyWrite,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyWrite,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyWrite,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyWrite,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
										Node:   "",
										Policy: PolicyWrite,
									},
								},
							},
						},
						{
							Partition: "deny",
							PolicyRules: PolicyRules{
								ACL: PolicyDeny,
								IdentityPrefixes: []*IdentityRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyDeny,
									},
								},
								KeyPrefixes: []*KeyRule{
									{
										Prefix: "",
										Policy: PolicyDeny,
									},
								},
								SessionPrefixes: []*SessionRule{
									{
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
				{name: "read-empty.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.node:read.allowed", prefix: "foo", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.node:write.denied", prefix: "foo", check: checkDenyNodeWrite, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.service:writeany.denied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.identity:writeany.denied", check: checkDenyIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "read-empty"}},
				{name: "read-empty.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "read-empty"}},

				{name: "write-empty.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.acl:write.allowed", prefix: "foo", check: checkAllowACLWrite, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.service:write.allowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.service:writeany.allowed", check: checkAllowServiceWriteAny, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.identity:write.allowed", prefix: "foo", check: checkAllowIdentityWrite, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.identity:writeany.allowed", check: checkAllowIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.key:write.allowed", prefix: "foo", check: checkAllowKeyWrite, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "write-empty"}},
				{name: "write-empty.session:write.allowed", prefix: "foo", check: checkAllowSessionWrite, entCtx: &AuthorizerContext{Partition: "write-empty"}},

				{name: "deny-empty.acl:read.denied", prefix: "foo", check: checkDenyACLRead, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.node:read.denied", prefix: "foo", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.node:write.denied", prefix: "foo", check: checkDenyNodeWrite, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.service:read.denied", prefix: "foo", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.service:writeany.denied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.identity:read.denied", prefix: "foo", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.identity:writeany.denied", check: checkDenyIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Partition: "deny-empty"}},
				{name: "deny-empty.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "deny-empty"}},

				{name: "read-deny.acl:read.denied", prefix: "foo", check: checkDenyACLRead, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.node:read.denied", prefix: "foo", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.node:write.denied", prefix: "foo", check: checkDenyNodeWrite, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.service:read.denied", prefix: "foo", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.service:writeany.denied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.identity:read.denied", prefix: "foo", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.identity:writeany.denied", check: checkDenyIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Partition: "read-deny"}},
				{name: "read-deny.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "read-deny"}},

				{name: "write-read.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.service:writeany.denied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.identity:writeany.denied", check: checkDenyIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "write-read"}},
				{name: "write-read.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "write-read"}},

				{name: "deny-read.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.node:read.allowed", prefix: "foo", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.node:write.denied", prefix: "foo", check: checkDenyNodeWrite, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.service:writeany.denied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.identity:writeany.denied", check: checkDenyIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "deny-read"}},
				{name: "deny-read.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "deny-read"}},

				{name: "read-prefix.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.node:read.allowed", prefix: "foo", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.node:write.denied", prefix: "foo", check: checkDenyNodeWrite, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.service:writeany.denied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.identity:writeany.denied", check: checkDenyIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "read-prefix"}},
				{name: "read-prefix.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "read-prefix"}},

				{name: "write-prefix.acl:read.allowed", prefix: "foo", check: checkAllowACLRead, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.acl:write.allowed", prefix: "foo", check: checkAllowACLWrite, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.service:read.allowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.service:write.allowed", prefix: "foo", check: checkAllowServiceWrite, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.service:writeany.allowed", check: checkAllowServiceWriteAny, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.identity:read.allowed", prefix: "foo", check: checkAllowIdentityRead, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.identity:write.allowed", prefix: "foo", check: checkAllowIdentityWrite, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.identity:writeany.allowed", check: checkAllowIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.key:read.allowed", prefix: "foo", check: checkAllowKeyRead, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.key:write.allowed", prefix: "foo", check: checkAllowKeyWrite, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.session:read.allowed", prefix: "foo", check: checkAllowSessionRead, entCtx: &AuthorizerContext{Partition: "write-prefix"}},
				{name: "write-prefix.session:write.allowed", prefix: "foo", check: checkAllowSessionWrite, entCtx: &AuthorizerContext{Partition: "write-prefix"}},

				{name: "deny-prefix.acl:read.denied", prefix: "foo", check: checkDenyACLRead, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.acl:write.denied", prefix: "foo", check: checkDenyACLWrite, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.node:read.denied", prefix: "foo", check: checkDenyNodeRead, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.node:write.denied", prefix: "foo", check: checkDenyNodeWrite, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.service:read.denied", prefix: "foo", check: checkDenyServiceRead, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.service:write.denied", prefix: "foo", check: checkDenyServiceWrite, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.service:writeany.denied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.identity:read.denied", prefix: "foo", check: checkDenyIdentityRead, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.identity:write.denied", prefix: "foo", check: checkDenyIdentityWrite, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.identity:writeany.denied", check: checkDenyIdentityWriteAny, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.key:read.denied", prefix: "foo", check: checkDenyKeyRead, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.key:write.denied", prefix: "foo", check: checkDenyKeyWrite, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.session:read.denied", prefix: "foo", check: checkDenySessionRead, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
				{name: "deny-prefix.session:write.denied", prefix: "foo", check: checkDenySessionWrite, entCtx: &AuthorizerContext{Partition: "deny-prefix"}},
			},
		},
		"Node Read - imported node - Wildcard partition with service write (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading nodes imported from some-peer is allowed across partitions for tokens with global
				// service:write permissions.
				{
					name:   "NodeReadAllowed",
					prefix: "any",
					check:  checkAllowNodeRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "*", Peer: "some-peer"}},
			},
		},
		"Node Read - imported node - Wildcard partition with node read all (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading nodes imported from some-peer is allowed across partitions for tokens with global
				// node:read permissions.
				{
					name:   "NodeReadAllowed",
					prefix: "any",
					check:  checkAllowNodeRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "*", Peer: "some-peer"}},
			},
		},
		"Node Read - imported node - Exact partition with service write (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "importer",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading nodes imported from some-peer is allowed across partitions for tokens with
				// service:write permissions in that partition. These tokens may exist in a different partition.
				{
					name:   "NodeReadAllowed",
					prefix: "any",
					check:  checkAllowNodeRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "*", Peer: "some-peer"}},
			},
		},
		"Node Read - imported node - Exact partition with node read all (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "importer",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading nodes imported from some-peer is allowed across partitions for tokens with
				// node:read permissions in that partition. These tokens may exist in a different partition
				{
					name:   "NodeReadAllowed",
					prefix: "any",
					check:  checkAllowNodeRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "*", Peer: "some-peer"}},
			},
		},
		"Node Read - imported node - Exact partition with node read on node with same name (Default)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "importer",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "same-namespace",
									PolicyRules: PolicyRules{
										Nodes: []*NodeRule{
											{
												Name:   "same-name-node",
												Policy: PolicyRead,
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
				// Permissions for a node with a given name/namespace do not grant permission to read an imported
				// node with that same name/namespace.
				{
					name:   "NodeReadAllowed",
					prefix: "same-name-node",
					check:  checkDefaultNodeRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "same-namespace", Peer: "some-peer"}},
			},
		},
		"Node Read - transitive import not allowed with write:any service or read:all node (Default)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "different-local-partition",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
								NodePrefixes: []*NodeRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "different-local-partition"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"partition-importing-from-peer": {
						"default": {
							"foo": {"different-local-partition"},
						},
					},
				}}
			},
			checks: []aclCheck{
				// nodes imported from a peer cannot be exported to another local partition
				{
					name:   "CheckDefaultNodeRead",
					prefix: "any",
					check:  checkDefaultNodeRead,
					entCtx: &AuthorizerContext{
						Partition: "partition-importing-from-peer",
						Namespace: "*",
						Peer:      "some-peer",
					}},
			},
		},
		"Node Read - Cross Partition from default (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "default",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"bar": {"default"},
							"foo": {"other"},
						},
					},
				}}
			},
			checks: []aclCheck{
				// Read to any node name in the exporter partition is allowed from default because we don't know  what
				// nodes are assigned to the exported "bar" service.
				{name: "NodeReadAllowed", prefix: "any", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "exporter"}},
			},
		},
		"Node Read - Cross Partition from non-default (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "alpha"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo": {"alpha"},
							"bar": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				// Read to any node name in the exporter partition is allowed from alpha because we don't know what
				// nodes are assigned to the exported "foo" service.
				{name: "NodeReadAllowed", prefix: "any", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "exporter"}},
			},
		},
		"Node Read - Cross Partition - No export to local partition": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "alpha"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo": {"default"},
							"bar": {"other"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "NodeReadDefault", prefix: "any", check: checkDefaultNodeRead, entCtx: &AuthorizerContext{Partition: "exporter"}},
			},
		},
		"Node Read - Cross Partition - Exported to local partition but policy has no rules in it": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "not-ACLIdentityPartition",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo": {"alpha"},
							"bar": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "NodeReadDefault", prefix: "any", check: checkDefaultNodeRead, entCtx: &AuthorizerContext{Partition: "exporter"}},
			},
		},
		"Node Read - Cross Partition when can read all nodes from default": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "default",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{{
									Name:   "",
									Policy: PolicyRead},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo": {"alpha"},
							"bar": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				// Read to any node name in the exporter partition is allowed from default because we don't know  what
				// nodes are assigned to the exported "bar" service.
				{name: "NodeReadAllowed", prefix: "bar", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "exporter"}},
			},
		},
		"Node Read - Cross Partition when can read all nodes from non-default": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{{
									Name:   "",
									Policy: PolicyRead},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo": {"alpha"},
							"bar": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				// Read to any node name in the exporter partition is allowed from alpha because we don't know  what
				// nodes are assigned to the "foo" service.
				{name: "NodeReadAllowed", prefix: "foo", check: checkAllowNodeRead, entCtx: &AuthorizerContext{Partition: "exporter"}},
			},
		},
		"Service Read - imported service - Wildcard partition with service write (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading services imported from some-peer is allowed across partitions for tokens with global
				// service:write permissions.
				{
					name:   "ServiceReadAllowed",
					prefix: "any",
					check:  checkAllowServiceRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "any", Peer: "some-peer"}},
			},
		},
		"Service Read - imported service - Wildcard partition with service read all (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "",
							PolicyRules: PolicyRules{
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading services imported from some-peer is allowed across partitions for tokens with global
				// service:read permissions.
				{
					name:   "ServiceReadAllowed",
					prefix: "any",
					check:  checkAllowServiceRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "any", Peer: "some-peer"}},
			},
		},
		"Service Read - imported service - Exact partition with service write (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "importer",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading services imported from some-peer is allowed across partitions for tokens with
				// service:write permissions in that partition. These tokens may exist in a different partition.
				{
					name:   "ServiceReadAllowed",
					prefix: "any",
					check:  checkAllowServiceRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "any", Peer: "some-peer"}},
			},
		},
		"Service Read - imported service - Exact partition with service read all (Allow)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "importer",
							PolicyRules: PolicyRules{
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{
				// Reading services imported from some-peer is allowed across partitions for tokens with
				// node:read permissions in that partition. These tokens may exist in a different partition
				{
					name:   "ServiceReadAllowed",
					prefix: "any",
					check:  checkAllowServiceRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "any", Peer: "some-peer"}},
			},
		},
		"Service Read - imported service - Exact partition with service read on service with same name (Default)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "importer",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "same-namespace",
									PolicyRules: PolicyRules{
										Services: []*ServiceRule{
											{
												Name:   "same-name-service",
												Policy: PolicyRead,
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
				// Permissions for a service with a given name/namespace do not grant permission to read an imported
				// service with that same name/namespace.
				{
					name:   "ServiceReadAllowed",
					prefix: "same-name-service",
					check:  checkDefaultServiceRead,
					entCtx: &AuthorizerContext{Partition: "importer", Namespace: "same-namespace", Peer: "some-peer"}},
			},
		},
		"Service Read - transitive import not allowed with write:any or read:all (Default)": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "different-local-partition",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
								ServicePrefixes: []*ServiceRule{
									{
										Name:   "",
										Policy: PolicyRead,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "different-local-partition"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"partition-importing-from-peer": {
						"default": {
							"foo": {"different-local-partition"},
						},
					},
				}}
			},
			checks: []aclCheck{
				// services imported from a peer cannot be exported to another local partition
				{
					name:   "CheckDefaultServiceRead",
					prefix: "any",
					check:  checkDefaultServiceRead,
					entCtx: &AuthorizerContext{Partition: "partition-importing-from-peer", Namespace: "any", Peer: "some-peer"}},
			},
		},
		"Service Read - Cross Partition from default": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "default",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo":               {"alpha"},
							"bar":               {"default"},
							"bar-sidecar-proxy": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadDefault", prefix: "foo", check: checkDefaultServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},

				// Both the destination name and proxy name should be readable.
				{name: "ServiceReadAllowed", prefix: "bar", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
				{name: "ServiceReadAllowed", prefix: "bar-sidecar-proxy", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
			},
		},
		"Service Read - Cross Partition when can read all services in default namespaces": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "default",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "default",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyRead,
											},
										},
									},
								},
							},
						},
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "default",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyRead,
											},
										},
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo":               {"alpha"},
							"bar":               {"default"},
							"bar-sidecar-proxy": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadAllowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},

				// Both the destination name and proxy name should be readable.
				{name: "ServiceReadAllowed", prefix: "bar", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
				{name: "ServiceReadAllowed", prefix: "bar-sidecar-proxy", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
			},
		},
		"Service Read - Cross Partition when can read all services in non-default namespace": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "default",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "namespace1",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyRead,
											},
										},
									},
								},
							},
						},
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "namespace2",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyRead,
											},
										},
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"ns-exporter": {
							"foo":               {"default"},
							"bar":               {"alpha"},
							"bar-sidecar-proxy": {"alpha"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadDefault", prefix: "foo", check: checkDefaultServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
				{name: "ServiceReadAllowed", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "ns-exporter", Partition: "exporter"}},

				// Both the destination name and proxy name should be readable.
				{name: "ServiceReadAllowed", prefix: "bar", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "ns-exporter", Partition: "exporter"}},
				{name: "ServiceReadAllowed", prefix: "bar-sidecar-proxy", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "ns-exporter", Partition: "exporter"}},
			},
		},
		"Service Read - Cross Partition from non-default": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "alpha"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo":               {"alpha"},
							"foo-sidecar-proxy": {"alpha"},
							"bar":               {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadAllowed", prefix: "bar", check: checkDefaultServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},

				// Both the destination name and proxy name should be readable.
				{name: "ServiceReadDefault", prefix: "foo", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
				{name: "ServiceReadAllowed", prefix: "foo-sidecar-proxy", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
			},
		},
		"Service Read - Cross Partition wildcard name": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "default",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"*": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadAllowed", prefix: "bar", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
			},
		},
		"Service Read - Cross Partition wildcard namespace": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "default",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"*": {
							"*": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadAllowed", prefix: "bar", check: checkAllowServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
			},
		},
		"Service Read - Cross Partition - No export to local partition": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "alpha"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo": {"exporter"},
							"bar": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadDefault", prefix: "foo", check: checkDefaultServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
				{name: "ServiceReadAllowed", prefix: "bar", check: checkDefaultServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
			},
		},
		"Service Read - Exported to local partition but policy has no rules in it": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "not-ACLIdentityPartition",
							PolicyRules: PolicyRules{
								Services: []*ServiceRule{
									{
										Name:   "anything",
										Policy: PolicyWrite,
									},
								},
							},
						},
					},
				},
			},
			configFunc: func(c *Config) {
				c.ACLIdentityPartition = "default"
				c.ExportFetcher = &testPartitionInfo{exportedServices: map[string]map[string]map[string][]string{
					"exporter": {
						"default": {
							"foo": {"exporter"},
							"bar": {"default"},
						},
					},
				}}
			},
			checks: []aclCheck{
				{name: "ServiceReadDefault", prefix: "foo", check: checkDefaultServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
				{name: "ServiceReadAllowed", prefix: "bar", check: checkDefaultServiceRead, entCtx: &AuthorizerContext{Namespace: "default", Partition: "exporter"}},
			},
		},
		"Service Write Any - Denied1": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "",
							NamespacePrefixes: []*NamespaceRule{
								{
									Namespace: "",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyDeny,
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
				{name: "ServiceWriteAnyDenied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "*", Partition: "*"}},
			},
		},
		"Service Write Any - Denied2": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "",
							NamespacePrefixes: []*NamespaceRule{
								{
									Namespace: "",
									PolicyRules: PolicyRules{
										// rule covers every possible service. Hence, deny on servicewriteany.
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyRead,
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
				{name: "ServiceWriteAnyDenied", check: checkDenyServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "*", Partition: "*"}},
			},
		},
		"Service Write Any - Default": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "foo",
							NamespacePrefixes: []*NamespaceRule{
								{
									Namespace: "",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyRead,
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
				{name: "ServiceWriteAnyDefault", check: checkDefaultServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "*", Partition: "*"}},
			},
		},
		"Service Write Any - allowed": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "",
							NamespacePrefixes: []*NamespaceRule{
								{
									Namespace: "",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "",
												Policy: PolicyRead,
											},
										},
										Services: []*ServiceRule{
											{
												Name:   "anything",
												Policy: PolicyWrite,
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
				{name: "ServiceWriteAnyAllowed", check: checkAllowServiceWriteAny, entCtx: &AuthorizerContext{Namespace: "*", Partition: "*"}},
			},
		},
		"Service Read Prefix": {
			policy: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					PartitionPrefixes: []*PartitionRule{
						{
							Partition: "foo",
							NamespacePrefixes: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "api1",
												Policy: PolicyRead,
											},
										},
									},
								},
							},
							Namespaces: []*NamespaceRule{
								{
									Namespace: "other-bar",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "api3",
												Policy: PolicyRead,
											},
										},
									},
								},
							},
						},
						{
							Partition: "",
							NamespacePrefixes: []*NamespaceRule{
								{
									Namespace: "",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "api2",
												Policy: PolicyRead,
											},
										},
									},
								},
							},
						},
					},
					Partitions: []*PartitionRule{
						{
							Partition: "other-foo",
							NamespacePrefixes: []*NamespaceRule{
								{
									Namespace: "",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "api4",
												Policy: PolicyRead,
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
				{name: "ServiceReadPrefixAllowed", prefix: "api1-", check: checkAllowServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "bar1", Partition: "foo1"}},
				{name: "ServiceReadPrefixAllowed", prefix: "api3-", check: checkAllowServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "other-bar", Partition: "foo1"}},
				{name: "ServiceReadPrefixAllowed", prefix: "api4-", check: checkAllowServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "*", Partition: "other-foo"}},
				{name: "ServiceReadPrefixDefault", prefix: "api1-", check: checkDefaultServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "other-bar", Partition: "foo1"}},
				{name: "ServiceReadPrefixDefault", prefix: "api", check: checkDefaultServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "bar1", Partition: "foo1"}},
				{name: "ServiceReadPrefixDefault", prefix: "api1", check: checkDefaultServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "foo", Partition: "foo1"}},
				{name: "ServiceReadPrefixDefault", prefix: "api1", check: checkDefaultServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "bar1", Partition: "bar"}},
				{name: "ServiceReadPrefixDefault", prefix: "api1", check: checkDefaultServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "*", Partition: "other-foo"}},
				{name: "ServiceReadPrefixDefault", prefix: "api3", check: checkDefaultServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "*", Partition: "other-foo"}},
				{name: "ServiceReadPrefixAny", prefix: "api2-", check: checkAllowServiceReadPrefix, entCtx: &AuthorizerContext{Namespace: "*", Partition: "*"}},
			},
		},
		"exported services": {
			policy: &Policy{
				PolicyRules: PolicyRules{},
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "alpha",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										ServicePrefixes: []*ServiceRule{
											{
												Name:   "asdf",
												Policy: PolicyWrite,
											},
										},
									},
								},
							},
						},
					},
				},
			},
			checks: []aclCheck{},
		},
	}

	for name, tcase := range cases {
		name := name
		tcase := tcase
		t.Run(name, func(t *testing.T) {
			run(t, tcase)
		})
	}
}

func TestAnyAllowedEnt(t *testing.T) {
	type radixInsertion struct {
		segment string
		value   *namespaceAuthorizerRadixLeaf
	}

	type testCase struct {
		insertions []radixInsertion

		readEnforcement  EnforcementDecision
		writeEnforcement EnforcementDecision
	}

	rules := PolicyRules{
		Nodes: []*NodeRule{{
			Name: "", Policy: PolicyDeny},
		},
		NodePrefixes: []*NodeRule{{
			Name: "", Policy: PolicyDeny},
		},
		Services: []*ServiceRule{{
			Name: "", Policy: PolicyDeny},
		},
		ServicePrefixes: []*ServiceRule{{
			Name: "", Policy: PolicyDeny},
		},
	}
	denyAuthz, err := newPolicyAuthorizerFromRules(&rules, nil)
	require.NoError(t, err)

	rules.Nodes[0].Policy = PolicyRead
	rules.NodePrefixes[0].Policy = PolicyRead
	rules.Services[0].Policy = PolicyRead
	rules.ServicePrefixes[0].Policy = PolicyRead
	readAuthz, err := newPolicyAuthorizerFromRules(&rules, nil)
	require.NoError(t, err)

	rules.Nodes[0].Policy = PolicyWrite
	rules.NodePrefixes[0].Policy = PolicyWrite
	rules.Services[0].Policy = PolicyWrite
	rules.Services[0].Intentions = PolicyWrite
	rules.ServicePrefixes[0].Policy = PolicyWrite
	rules.ServicePrefixes[0].Intentions = PolicyWrite
	writeAuthz, err := newPolicyAuthorizerFromRules(&rules, nil)
	require.NoError(t, err)

	cases := map[string]testCase{
		"no-rules-default": {
			readEnforcement:  Default,
			writeEnforcement: Default,
		},
		"prefix-write-allowed": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				// this shouldn't affect whether anyAllowed returns things are allowed
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-read-allowed": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-write-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-deny-other-write-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-deny-other-read-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-read-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-deny-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-deny-other-deny-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
				{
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

	intentionRead := func(authz *policyAuthorizer) EnforcementDecision {
		return authz.IntentionRead("*", nil)
	}
	intentionWrite := func(authz *policyAuthorizer) EnforcementDecision {
		return authz.IntentionWrite("*", nil)
	}
	nodeRead := func(authz *policyAuthorizer) EnforcementDecision {
		return authz.NodeRead("*", nil)
	}
	nodeWrite := func(authz *policyAuthorizer) EnforcementDecision {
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

func TestAllAllowedEnt_NamespaceAuthorizer(t *testing.T) {
	type radixInsertion struct {
		segment string
		value   *namespaceAuthorizerRadixLeaf
	}

	type testCase struct {
		insertions []radixInsertion

		readEnforcement  EnforcementDecision
		writeEnforcement EnforcementDecision
	}

	rules := PolicyRules{
		Nodes: []*NodeRule{{
			Name: "", Policy: PolicyDeny},
		},
		NodePrefixes: []*NodeRule{{
			Name: "", Policy: PolicyDeny},
		},
		Services: []*ServiceRule{{
			Name: "", Policy: PolicyDeny},
		},
		ServicePrefixes: []*ServiceRule{{
			Name: "", Policy: PolicyDeny},
		},
	}
	denyAuthz, err := newPolicyAuthorizerFromRules(&rules, nil)
	require.NoError(t, err)

	rules.Nodes[0].Policy = PolicyRead
	rules.NodePrefixes[0].Policy = PolicyRead
	rules.Services[0].Policy = PolicyRead
	rules.ServicePrefixes[0].Policy = PolicyRead
	readAuthz, err := newPolicyAuthorizerFromRules(&rules, nil)
	require.NoError(t, err)

	rules.Nodes[0].Policy = PolicyWrite
	rules.NodePrefixes[0].Policy = PolicyWrite
	rules.Services[0].Policy = PolicyWrite
	rules.Services[0].Intentions = PolicyWrite
	rules.ServicePrefixes[0].Policy = PolicyWrite
	rules.ServicePrefixes[0].Intentions = PolicyWrite
	writeAuthz, err := newPolicyAuthorizerFromRules(&rules, nil)
	require.NoError(t, err)

	cases := map[string]testCase{
		"no-rules-default": {
			readEnforcement:  Default,
			writeEnforcement: Default,
		},
		"prefix-write-allowed": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-read-allowed": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-deny": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-write-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-allow-other-write-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: writeAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Allow,
		},
		"prefix-allow-other-read-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-read-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						exact: readAuthz,
					},
				},
			},
			readEnforcement:  Allow,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-deny-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement:  Deny,
			writeEnforcement: Deny,
		},
		"prefix-allow-other-deny-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &namespaceAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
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

	intentionRead := func(authz *policyAuthorizer) EnforcementDecision {
		return authz.IntentionRead("*", nil)
	}
	intentionWrite := func(authz *policyAuthorizer) EnforcementDecision {
		return authz.IntentionWrite("*", nil)
	}
	nodeRead := func(authz *policyAuthorizer) EnforcementDecision {
		return authz.NodeRead("*", nil)
	}
	nodeWrite := func(authz *policyAuthorizer) EnforcementDecision {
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

func TestAllAllowedEnt_PartitionAuthorizer(t *testing.T) {
	type radixInsertion struct {
		segment string
		value   *partitionAuthorizerRadixLeaf
	}

	type testCase struct {
		insertions []radixInsertion

		readEnforcement EnforcementDecision
	}

	rules := PolicyRules{
		Nodes: []*NodeRule{{
			Name: "", Policy: PolicyDeny},
		},
		NodePrefixes: []*NodeRule{{
			Name: "", Policy: PolicyDeny},
		},
		Services: []*ServiceRule{{
			Name: "", Policy: PolicyDeny},
		},
		ServicePrefixes: []*ServiceRule{{
			Name: "", Policy: PolicyDeny},
		},
	}
	var denyCtx PolicyMerger
	denyCtx.init()
	denyCtx.policyRulesMergeContext.merge(&rules)
	denyPolicy := denyCtx.Policy()

	denyAuthz, err := newNamespaceAuthorizer(denyPolicy, nil)
	require.NoError(t, err)

	rules.Nodes[0].Policy = PolicyRead
	rules.NodePrefixes[0].Policy = PolicyRead
	rules.Services[0].Policy = PolicyRead
	rules.ServicePrefixes[0].Policy = PolicyRead

	var readCtx PolicyMerger
	readCtx.init()
	readCtx.policyRulesMergeContext.merge(&rules)
	readPolicy := readCtx.Policy()
	readAuthz, err := newNamespaceAuthorizer(readPolicy, nil)
	require.NoError(t, err)

	rules.Nodes[0].Policy = PolicyWrite
	rules.NodePrefixes[0].Policy = PolicyWrite
	rules.Services[0].Policy = PolicyWrite
	rules.ServicePrefixes[0].Policy = PolicyWrite

	var writeCtx PolicyMerger
	writeCtx.init()
	writeCtx.policyRulesMergeContext.merge(&rules)
	writePolicy := writeCtx.Policy()
	writeAuthz, err := newNamespaceAuthorizer(writePolicy, nil)
	require.NoError(t, err)

	cases := map[string]testCase{
		"no-rules-default": {
			readEnforcement: Default,
		},
		"prefix-read-allowed": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &partitionAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement: Allow,
		},
		"prefix-deny": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &partitionAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement: Deny,
		},
		"prefix-allow-other-read-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &partitionAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &partitionAuthorizerRadixLeaf{
						prefix: readAuthz,
					},
				},
			},
			readEnforcement: Allow,
		},
		"prefix-allow-other-read-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &partitionAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &partitionAuthorizerRadixLeaf{
						exact: readAuthz,
					},
				},
			},
			readEnforcement: Allow,
		},
		"prefix-allow-other-deny-prefix": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &partitionAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &partitionAuthorizerRadixLeaf{
						prefix: denyAuthz,
					},
				},
			},
			readEnforcement: Deny,
		},
		"prefix-allow-other-deny-exact": {
			insertions: []radixInsertion{
				{
					segment: "",
					value: &partitionAuthorizerRadixLeaf{
						prefix: writeAuthz,
					},
				},
				{
					segment: "foo",
					value: &partitionAuthorizerRadixLeaf{
						exact: denyAuthz,
					},
				},
			},
			readEnforcement: Deny,
		},
	}

	serviceRead := func(authz *namespaceAuthorizer) EnforcementDecision {
		return authz.ServiceReadAll(nil)
	}
	nodeRead := func(authz *namespaceAuthorizer) EnforcementDecision {
		return authz.NodeReadAll(nil)
	}
	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			tree := radix.New()

			for _, insertion := range tcase.insertions {
				tree.Insert(insertion.segment, insertion.value)
			}

			authz := &partitionAuthorizer{
				partitions: tree,
			}

			require.Equal(t, tcase.readEnforcement, authz.allAllowed(serviceRead))
			require.Equal(t, tcase.readEnforcement, authz.allAllowed(nodeRead))
		})
	}
}

func TestPartitionAuthorizer_NamespaceAccessPolicyLine(t *testing.T) {
	rules := `
	namespace_prefix "prefix-can-write" {
		policy = "write"
	}

	namespace "can-read" {
		policy = "read"
	}

	partition "part1" {
		namespace_prefix "b-prefix-can-write" {
			policy = "write"
		}

		namespace_prefix "b-prefix-can-read" {
			policy = "read"
		}

		namespace "b-can-read" {
			policy = "read"
		}

		namespace "b-can-write" {
			policy = "write"
		}
	}

	partition_prefix "pre-part2" {
		namespace_prefix "c-prefix-can-write" {
			policy = "write"
		}

		namespace_prefix "c-prefix-can-read" {
			policy = "read"
		}

		namespace "c-can-read" {
			policy = "read"
		}

		namespace "c-can-write" {
			policy = "write"
		}
	}

	partition "part-merge" {
		namespace "one" {
			policy = "read"
		}
	}

	partition "part-merge" {
		namespace "one" {
			policy = "write"
		}
	}

	partition "all-ns-via-prefix" {
		namespace_prefix "" {
			policy = "write"
		}
	}
`

	policy, err := NewPolicyFromSource(rules, nil, nil)
	require.NoError(t, err)

	authz, err := NewPolicyAuthorizerWithDefaults(DenyAll(), []*Policy{policy}, nil)
	require.NoError(t, err)

	t.Run("default partition", func(t *testing.T) {
		require.Equal(t, Deny, authz.NamespaceWrite("no-match", nil))
		require.Equal(t, Deny, authz.NamespaceRead("no-match", nil))

		require.Equal(t, Allow, authz.NamespaceWrite("prefix-can-write", nil))
		require.Equal(t, Allow, authz.NamespaceRead("prefix-can-write", nil))
		require.Equal(t, Allow, authz.NamespaceRead("can-read", nil))
	})

	t.Run("no partition match", func(t *testing.T) {
		ctx := &AuthorizerContext{Partition: "other"}

		require.Equal(t, Deny, authz.NamespaceWrite("b-prefix-can-write-a", ctx))
		require.Equal(t, Deny, authz.NamespaceRead("b-prefix-can-write-a", ctx))
	})

	t.Run("partition exact", func(t *testing.T) {
		ctx := &AuthorizerContext{Partition: "part1"}

		t.Run("namespace prefix", func(t *testing.T) {
			require.Equal(t, Allow, authz.NamespaceWrite("b-prefix-can-write-a", ctx))
			require.Equal(t, Deny, authz.NamespaceWrite("other-ns", ctx))

			require.Equal(t, Allow, authz.NamespaceRead("b-prefix-can-write-a", ctx))
			require.Equal(t, Deny, authz.NamespaceRead("other-ns", ctx))

			require.Equal(t, Allow, authz.NamespaceRead("b-prefix-can-read-a", ctx))
			require.Equal(t, Deny, authz.NamespaceWrite("b-prefix-can-read-a", ctx))
		})
		t.Run("namespace exact", func(t *testing.T) {
			require.Equal(t, Allow, authz.NamespaceWrite("b-can-write", ctx))
			require.Equal(t, Allow, authz.NamespaceRead("b-can-read", ctx))
			require.Equal(t, Deny, authz.NamespaceWrite("b-can-read", ctx))
		})
	})

	t.Run("partition prefix", func(t *testing.T) {
		ctx := &AuthorizerContext{Partition: "pre-part2-extra"}

		t.Run("namespace prefix", func(t *testing.T) {
			require.Equal(t, Allow, authz.NamespaceWrite("c-prefix-can-write-a", ctx))
			require.Equal(t, Deny, authz.NamespaceWrite("other-ns", ctx))

			require.Equal(t, Allow, authz.NamespaceRead("c-prefix-can-write-a", ctx))
			require.Equal(t, Deny, authz.NamespaceRead("other-ns", ctx))

			require.Equal(t, Allow, authz.NamespaceRead("c-prefix-can-read-a", ctx))
			require.Equal(t, Deny, authz.NamespaceWrite("c-prefix-can-read-a", ctx))
		})
		t.Run("namespace exact", func(t *testing.T) {
			require.Equal(t, Allow, authz.NamespaceWrite("c-can-write", ctx))
			require.Equal(t, Allow, authz.NamespaceRead("c-can-read", ctx))
			require.Equal(t, Deny, authz.NamespaceWrite("c-can-read", ctx))
		})
	})

	t.Run("merge precedence", func(t *testing.T) {
		ctx := &AuthorizerContext{Partition: "part-merge"}
		require.Equal(t, Allow, authz.NamespaceWrite("one", ctx))
	})

	t.Run("default namespace via wildcard", func(t *testing.T) {
		ctxBad := &AuthorizerContext{Partition: "anything-else"}
		require.Equal(t, Deny, authz.NamespaceWrite("default", ctxBad))
		require.Equal(t, Deny, authz.NamespaceRead("default", ctxBad))

		ctxGood := &AuthorizerContext{Partition: "all-ns-via-prefix"}
		require.Equal(t, Allow, authz.NamespaceWrite("default", ctxGood))
		require.Equal(t, Allow, authz.NamespaceRead("default", ctxGood))
	})
}

func TestPartitionAuthorizer_NamespaceAccessDefaultsToOperator(t *testing.T) {
	type testCase struct {
		name          string
		rules         string
		expectedRead  EnforcementDecision
		expectedWrite EnforcementDecision
		namespace     string
	}

	run := func(t *testing.T, tc testCase) {
		policy, err := NewPolicyFromSource(tc.rules, nil, nil)
		require.NoError(t, err)

		authz, err := NewPolicyAuthorizerWithDefaults(DenyAll(), []*Policy{policy}, nil)
		require.NoError(t, err)

		if tc.namespace == "" {
			tc.namespace = "default"
		}

		require.Equal(t, tc.expectedRead, authz.NamespaceRead(tc.namespace, nil))
		require.Equal(t, tc.expectedWrite, authz.NamespaceWrite(tc.namespace, nil))
	}

	var testCases = []testCase{
		{
			name:         "operator read top-level",
			rules:        `operator = "read"`,
			expectedRead: Allow,
		},
		{
			name:          "operator write top-level",
			rules:         `operator = "write"`,
			expectedRead:  Allow,
			expectedWrite: Allow,
		},
		{
			name:         "operator read namespaced",
			rules:        `namespace "default" { operator = "read" }`,
			expectedRead: Allow,
		},
		{
			name:          "operator write namespaced",
			rules:         `namespace "default" { operator = "write" }`,
			expectedRead:  Allow,
			expectedWrite: Allow,
		},
		{
			name:         "operator read partition/namespaced",
			rules:        `partition "default" { namespace "default" { operator = "read" } }`,
			expectedRead: Allow,
		},
		{
			name:          "operator write partition/namespaced",
			rules:         `partition "default" { namespace "default" { operator = "write" } }`,
			expectedRead:  Allow,
			expectedWrite: Allow,
		},
		{
			name: "namespace rule overrides operator",
			rules: `
				operator = "write"

				partition "default" {
					namespace "ns1" {
						policy = "read"
					}
				}`,
			namespace:     "ns1",
			expectedRead:  Allow,
			expectedWrite: Deny,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestPartitionAuthorizer_TopLevelNamespacePolicyLine(t *testing.T) {
	t.Run("merge non-default namespace", func(t *testing.T) {
		meta := &EnterprisePolicyMeta{Namespace: "ns1"}

		rules := `policy = "read"`
		policy1, err := NewPolicyFromSource(rules, nil, meta)
		require.NoError(t, err)

		rules = `policy = "write"`
		policy2, err := NewPolicyFromSource(rules, nil, meta)
		require.NoError(t, err)

		authz, err := NewPolicyAuthorizerWithDefaults(DenyAll(), []*Policy{policy1, policy2}, nil)
		require.NoError(t, err)

		require.Equal(t, Allow, authz.NamespaceWrite("ns1", nil))
	})

	t.Run("error in default namespace", func(t *testing.T) {
		rules := `policy = "write"`
		_, err := NewPolicyFromSource(rules, nil, nil)
		testutil.RequireErrorContains(t, err, "not allowed in default namespace")
	})

}

type testPartitionInfo struct {
	// exportedServices is a map of [partition] -> [namespace] -> [service] -> [list of partitions the service is exported to]
	// This includes both the names of typical service instances and their corresponding sidecar proxy
	// instance names. Meaning that if service "web" is exported, "web-sidecar-proxy" instances will also be
	// shown as exported.
	exportedServices map[string]map[string]map[string][]string
}

func (p *testPartitionInfo) ExportsForPartition(partition string) ExportedServices {
	return ExportedServices{Data: p.exportedServices[partition]}
}
