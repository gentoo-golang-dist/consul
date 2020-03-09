// +build consulent

package acl

import (
	"testing"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
	"github.com/stretchr/testify/require"
)

const allTheRules = `
	acl = "read"
	operator = "read"
	keyring = "read"
	
	agent "foo" {
		policy = "write"
	}
	
	agent_prefix "" {
		policy = "read"
	}
	
	node "foo" {
		policy = "write"
	}
	
	node_prefix "" {
		policy = "read"
	}
	
	service "foo" {
		policy = "write"
		intentions = "write"
	}
	
	service_prefix "" {
		policy = "read"
		intentions = "deny"
	}
	
	key "foo" {
		policy = "write"
		sentinel {
			code = "main = rule { value == \"bar\" }"
			enforcementLevel = "hard-mandatory"
		}
	}
	
	key_prefix "" {
		policy = "write"
		sentinel {
			code = "main = rule { flags == 0 }"
			enforcementLevel = "soft-mandatory"
		}
	}

	session "foo" {
		policy = "write"
	}
	
	session_prefix "" {
		policy = "read"
	}
	
	event "foo" {
		policy = "write"
	}
	
	event_prefix "" {
		policy = "read"
	}
	
	query "foo" {
		policy = "write"
	}
	
	query_prefix "" {
		policy = "read"
	}
	
	namespace "foo" {
		acl = "write"
		
		node "baz" {
			policy = "read"
		}
		
		node_prefix "" {
			policy = "deny"
		}
		
		service "baz" {
			policy = "write"
			intentions = "write"
		}
		
		service_prefix "" {
			policy = "read"
			intentions = "deny"
		}
		
		key "baz" {
			policy = "write"
			sentinel {
				code = "main = rule { value == \"bar\" }"
				enforcementLevel = "hard-mandatory"
			}
		}
		
		key_prefix "" {
			policy = "write"
			sentinel {
				code = "main = rule { flags == 0 }"
				enforcementLevel = "soft-mandatory"
			}
		}
		
		session "baz" {
			policy = "write"
		}
		
		session_prefix "" {
			policy = "read"
		}
	}
	
	namespace_prefix "bar" {
		acl = "write"
		
		node "baz" {
			policy = "read"
		}
		
		node_prefix "" {
			policy = "deny"
		}
		
		service "baz" {
			policy = "write"
			intentions = "write"
		}
		
		service_prefix "" {
			policy = "read"
			intentions = "deny"
		}
		
		key "baz" {
			policy = "write"
			sentinel {
				code = "main = rule { value == \"bar\" }"
				enforcementLevel = "hard-mandatory"
			}
		}
		
		key_prefix "" {
			policy = "write"
			sentinel {
				code = "main = rule { flags == 0 }"
				enforcementLevel = "soft-mandatory"
			}
		}
		
		session "baz" {
			policy = "write"
		}
		
		session_prefix "" {
			policy = "read"
		}
	}
`

var allTheRulesPolicy *Policy = &Policy{
	PolicyRules: PolicyRules{
		ACL:      PolicyRead,
		Operator: PolicyRead,
		Keyring:  PolicyRead,
		Agents: []*AgentRule{
			&AgentRule{
				Node:   "foo",
				Policy: PolicyWrite,
			},
		},
		AgentPrefixes: []*AgentRule{
			&AgentRule{
				Node:   "",
				Policy: PolicyRead,
			},
		},
		Nodes: []*NodeRule{
			&NodeRule{
				Name:   "foo",
				Policy: PolicyWrite,
			},
		},
		NodePrefixes: []*NodeRule{
			&NodeRule{
				Name:   "",
				Policy: PolicyRead,
			},
		},
		Services: []*ServiceRule{
			&ServiceRule{
				Name:       "foo",
				Policy:     PolicyWrite,
				Intentions: PolicyWrite,
			},
		},
		ServicePrefixes: []*ServiceRule{
			&ServiceRule{
				Name:       "",
				Policy:     PolicyRead,
				Intentions: PolicyDeny,
			},
		},
		Keys: []*KeyRule{
			&KeyRule{
				Prefix: "foo",
				Policy: PolicyWrite,
				EnterpriseRule: EnterpriseRule{
					Sentinel: Sentinel{
						Code:             `main = rule { value == "bar" }`,
						EnforcementLevel: "hard-mandatory",
					},
				},
			},
		},
		KeyPrefixes: []*KeyRule{
			&KeyRule{
				Prefix: "",
				Policy: PolicyWrite,
				EnterpriseRule: EnterpriseRule{
					Sentinel: Sentinel{
						Code:             `main = rule { flags == 0 }`,
						EnforcementLevel: "soft-mandatory",
					},
				},
			},
		},
		Sessions: []*SessionRule{
			&SessionRule{
				Node:   "foo",
				Policy: PolicyWrite,
			},
		},
		SessionPrefixes: []*SessionRule{
			&SessionRule{
				Node:   "",
				Policy: PolicyRead,
			},
		},
		Events: []*EventRule{
			&EventRule{
				Event:  "foo",
				Policy: PolicyWrite,
			},
		},
		EventPrefixes: []*EventRule{
			&EventRule{
				Event:  "",
				Policy: PolicyRead,
			},
		},

		PreparedQueries: []*PreparedQueryRule{
			&PreparedQueryRule{
				Prefix: "foo",
				Policy: PolicyWrite,
			},
		},
		PreparedQueryPrefixes: []*PreparedQueryRule{
			&PreparedQueryRule{
				Prefix: "",
				Policy: PolicyRead,
			},
		},
	},
	EnterprisePolicyRules: EnterprisePolicyRules{
		Namespaces: []*NamespaceRule{
			&NamespaceRule{
				Namespace: "foo",
				PolicyRules: PolicyRules{
					ACL: PolicyWrite,
					Nodes: []*NodeRule{
						&NodeRule{
							Name:   "baz",
							Policy: PolicyRead,
						},
					},
					NodePrefixes: []*NodeRule{
						&NodeRule{
							Name:   "",
							Policy: PolicyDeny,
						},
					},
					Services: []*ServiceRule{
						&ServiceRule{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					ServicePrefixes: []*ServiceRule{
						&ServiceRule{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Keys: []*KeyRule{
						&KeyRule{
							Prefix: "baz",
							Policy: PolicyWrite,
							EnterpriseRule: EnterpriseRule{
								Sentinel: Sentinel{
									Code:             `main = rule { value == "bar" }`,
									EnforcementLevel: "hard-mandatory",
								},
							},
						},
					},
					KeyPrefixes: []*KeyRule{
						&KeyRule{
							Prefix: "",
							Policy: PolicyWrite,
							EnterpriseRule: EnterpriseRule{
								Sentinel: Sentinel{
									Code:             `main = rule { flags == 0 }`,
									EnforcementLevel: "soft-mandatory",
								},
							},
						},
					},
					Sessions: []*SessionRule{
						&SessionRule{
							Node:   "baz",
							Policy: PolicyWrite,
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
				Namespace: "bar",
				PolicyRules: PolicyRules{
					ACL: PolicyWrite,
					Nodes: []*NodeRule{
						&NodeRule{
							Name:   "baz",
							Policy: PolicyRead,
						},
					},
					NodePrefixes: []*NodeRule{
						&NodeRule{
							Name:   "",
							Policy: PolicyDeny,
						},
					},
					Services: []*ServiceRule{
						&ServiceRule{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					ServicePrefixes: []*ServiceRule{
						&ServiceRule{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Keys: []*KeyRule{
						&KeyRule{
							Prefix: "baz",
							Policy: PolicyWrite,
							EnterpriseRule: EnterpriseRule{
								Sentinel: Sentinel{
									Code:             `main = rule { value == "bar" }`,
									EnforcementLevel: "hard-mandatory",
								},
							},
						},
					},
					KeyPrefixes: []*KeyRule{
						&KeyRule{
							Prefix: "",
							Policy: PolicyWrite,
							EnterpriseRule: EnterpriseRule{
								Sentinel: Sentinel{
									Code:             `main = rule { flags == 0 }`,
									EnforcementLevel: "soft-mandatory",
								},
							},
						},
					},
					Sessions: []*SessionRule{
						&SessionRule{
							Node:   "baz",
							Policy: PolicyWrite,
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
	},
}

func TestPolicySourceParseEnt(t *testing.T) {
	t.Parallel()
	// ljoin := func(lines ...string) string {
	// 	return strings.Join(lines, "\n")
	// }

	type policyTest struct {
		Rules           string
		PolicyNamespace string
		Expected        *Policy
		Err             string
	}

	cases := map[string]policyTest{
		"All-The-Rules": policyTest{
			Rules:    allTheRules,
			Expected: allTheRulesPolicy,
		},
		"Invalid-Sentinel": policyTest{
			Rules: `
			key "foo" {
				policy = "write"
				sentinel {
					code = "this is not sentinel"
				}
			}
			`,
			Err: `"main" rule was not found`,
		},
		"Invalid-Sentinel-Namespace": policyTest{
			Rules: `
			namespace "bar" {
				key "foo" {
					policy = "write"
					sentinel {
						code = "this is not sentinel"
					}
				}
			}
			`,
			Err: `"main" rule was not found`,
		},
		"Invalid-Sentinel-Namespace-Prefix": policyTest{
			Rules: `
			namespace_prefix "bar" {
				key "foo" {
					policy = "write"
					sentinel {
						code = "this is not sentinel"
					}
				}
			}
			`,
			Err: `"main" rule was not found`,
		},
		"Implicit-Namespace": policyTest{
			Rules:           `acl = "write"`,
			PolicyNamespace: "foo",
			Expected: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						&NamespaceRule{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ACL: "write",
							},
						},
					},
				},
			},
		},
		"Operator-in-Namespace": policyTest{
			Rules: `namespace "foo" { operator = "read"}`,
			Err:   "operator rules are not allowed in namespaced policies",
		},
		"Operator-in-Implicit-Namespace": policyTest{
			Rules:           `operator = "read"`,
			PolicyNamespace: "foo",
			Err:             "operator rules are not allowed in namespaced policies",
		},
		"Operator-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { operator = "read"}`,
			Err:   "operator rules are not allowed in namespaced policies",
		},
		"Keyring-in-Namespace": policyTest{
			Rules: `namespace "foo" { keyring = "read"}`,
			Err:   "keyring rules are not allowed in namespaced policies",
		},
		"Keyring-in-Implicit-Namespace": policyTest{
			Rules:           `keyring = "read"`,
			PolicyNamespace: "foo",
			Err:             "keyring rules are not allowed in namespaced policies",
		},
		"Keyring-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { keyring = "read"}`,
			Err:   "keyring rules are not allowed in namespaced policies",
		},
		"Event-in-Namespace": policyTest{
			Rules: `namespace "foo" { event "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"Event-in-Implicit-Namespace": policyTest{
			Rules:           `event "foo" { policy = "read" }`,
			PolicyNamespace: "foo",
			Err:             "event rules are not allowed in namespaced policies",
		},
		"Event-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { event "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"Event-Prefix-in-Namespace": policyTest{
			Rules: `namespace "foo" { event_prefix "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"Event-Prefix-in-Implicit-Namespace": policyTest{
			Rules:           `event_prefix "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "event rules are not allowed in namespaced policies",
		},
		"Event-Prefix-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { event_prefix "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"PreparedQuery-in-Namespace": policyTest{
			Rules: `namespace "foo" { query "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-in-Implicit-Namespace": policyTest{
			Rules:           `query "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { query "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-Prefix-in-Namespace": policyTest{
			Rules: `namespace "foo" { query_prefix "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-Prefix-in-Implicit-Namespace": policyTest{
			Rules:           `query_prefix "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-Prefix-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { query_prefix "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"Agent-in-Namespace": policyTest{
			Rules: `namespace "foo" { agent "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"Agent-in-Implicit-Namespace": policyTest{
			Rules:           `agent "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "agent rules are not allowed in namespaced policies",
		},
		"Agent-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { agent "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"Agent-Prefix-in-Namespace": policyTest{
			Rules: `namespace "foo" { agent_prefix "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"Agent-Prefix-in-Implicit-Namespace": policyTest{
			Rules:           `agent_prefix "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "agent rules are not allowed in namespaced policies",
		},
		"Agent-Prefix-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { agent_prefix "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"NodeWrite-in-Namespace": policyTest{
			Rules: `namespace "foo" { node "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-in-Implicit-Namespace": policyTest{
			Rules:           `node "foo" { policy = "write"}`,
			PolicyNamespace: "foo",
			Err:             "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { node "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-Prefix-in-Namespace": policyTest{
			Rules: `namespace "foo" { node_prefix "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-Prefix-in-Implicit-Namespace": policyTest{
			Rules:           `node_prefix "foo" { policy = "write"}`,
			PolicyNamespace: "foo",
			Err:             "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-Prefix-in-Namespace-Prefix": policyTest{
			Rules: `namespace_prefix "foo" { node_prefix "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"Namespace-Prefix-in-Implicit-Namespace": policyTest{
			Rules:           `namespace_prefix "foo" { acl = "write" }`,
			PolicyNamespace: "foo",
			Err:             "Invalid policy rules: namespaced policy cannot use namespace_prefix rules",
		},
		"Other-Namespace-in-Implicit-Namespace": policyTest{
			Rules:           `namespace "bar" { acl = "write"}`,
			PolicyNamespace: "foo",
			Err:             "Invalid policy rules: namespaced policy cannot define rules for other namespaces",
		},
	}

	for name, tc := range cases {
		name := name
		tc := tc
		t.Run(name, func(t *testing.T) {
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
			var entMeta *EnterprisePolicyMeta
			if tc.PolicyNamespace != "" {
				entMeta = &EnterprisePolicyMeta{
					Namespace: tc.PolicyNamespace,
				}
			}

			actual, err := NewPolicyFromSource("", 0, tc.Rules, SyntaxCurrent, entConf, entMeta)
			if tc.Err != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.Err)
			} else {
				require.NoError(t, err)
				require.NotNil(t, actual)
				require.Equal(t, tc.Expected, actual)
			}
		})
	}
}
