//go:build consulent
// +build consulent

package acl

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
)

const allTheRules = `
	acl = "read"
	operator = "read"
	mesh = "read"
	peering = "read"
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

	identity "foo" {
		policy = "write"
		intentions = "write"
	}
	
	identity_prefix "" {
		policy = "read"
		intentions = "deny"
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
		
		identity "baz" {
			policy = "write"
			intentions = "write"
		}
		
		identity_prefix "" {
			policy = "read"
			intentions = "deny"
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

		identity "baz" {
			policy = "write"
			intentions = "write"
		}
		
		identity_prefix "" {
			policy = "read"
			intentions = "deny"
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

	partition "foo" {
		acl = "write"

		node "baz" {
			policy = "read"
		}

		node_prefix "" {
			policy = "deny"
		}

		identity "baz" {
			policy = "write"
			intentions = "write"
		}

		identity_prefix "" {
			policy = "read"
			intentions = "deny"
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

		namespace "bar" {
			acl = "write"

			node "baz" {
				policy = "read"
			}

			node_prefix "" {
				policy = "deny"
			}

			identity "baz" {
				policy = "write"
				intentions = "write"
			}

			identity_prefix "" {
				policy = "read"
				intentions = "deny"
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

		namespace_prefix "baz" {
			acl = "write"

			node "baz" {
				policy = "read"
			}

			node_prefix "" {
				policy = "deny"
			}

			identity "baz" {
				policy = "write"
				intentions = "write"
			}

			identity_prefix "" {
				policy = "read"
				intentions = "deny"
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
	}

	partition_prefix "bar" {
		acl = "write"

		node "baz" {
			policy = "read"
		}

		node_prefix "" {
			policy = "deny"
		}

		identity "baz" {
			policy = "write"
			intentions = "write"
		}

		identity_prefix "" {
			policy = "read"
			intentions = "deny"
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

		namespace "baz" {
			acl = "write"

			node "baz" {
				policy = "read"
			}

			node_prefix "" {
				policy = "deny"
			}

			identity "baz" {
				policy = "write"
				intentions = "write"
			}

			identity_prefix "" {
				policy = "read"
				intentions = "deny"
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

		namespace_prefix "zoo" {
			acl = "write"

			node "baz" {
				policy = "read"
			}

			node_prefix "" {
				policy = "deny"
			}

			identity "baz" {
				policy = "write"
				intentions = "write"
			}

			identity_prefix "" {
				policy = "read"
				intentions = "deny"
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
	}
`

var allTheRulesPolicy *Policy = &Policy{
	PolicyRules: PolicyRules{
		ACL:      PolicyRead,
		Operator: PolicyRead,
		Mesh:     PolicyRead,
		Peering:  PolicyRead,
		Keyring:  PolicyRead,
		Agents: []*AgentRule{
			{
				Node:   "foo",
				Policy: PolicyWrite,
			},
		},
		AgentPrefixes: []*AgentRule{
			{
				Node:   "",
				Policy: PolicyRead,
			},
		},
		Nodes: []*NodeRule{
			{
				Name:   "foo",
				Policy: PolicyWrite,
			},
		},
		NodePrefixes: []*NodeRule{
			{
				Name:   "",
				Policy: PolicyRead,
			},
		},
		Identities: []*IdentityRule{
			{
				Name:       "foo",
				Policy:     PolicyWrite,
				Intentions: PolicyWrite,
			},
		},
		IdentityPrefixes: []*IdentityRule{
			{
				Name:       "",
				Policy:     PolicyRead,
				Intentions: PolicyDeny,
			},
		},
		Services: []*ServiceRule{
			{
				Name:       "foo",
				Policy:     PolicyWrite,
				Intentions: PolicyWrite,
			},
		},
		ServicePrefixes: []*ServiceRule{
			{
				Name:       "",
				Policy:     PolicyRead,
				Intentions: PolicyDeny,
			},
		},
		Keys: []*KeyRule{
			{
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
			{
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
			{
				Node:   "foo",
				Policy: PolicyWrite,
			},
		},
		SessionPrefixes: []*SessionRule{
			{
				Node:   "",
				Policy: PolicyRead,
			},
		},
		Events: []*EventRule{
			{
				Event:  "foo",
				Policy: PolicyWrite,
			},
		},
		EventPrefixes: []*EventRule{
			{
				Event:  "",
				Policy: PolicyRead,
			},
		},

		PreparedQueries: []*PreparedQueryRule{
			{
				Prefix: "foo",
				Policy: PolicyWrite,
			},
		},
		PreparedQueryPrefixes: []*PreparedQueryRule{
			{
				Prefix: "",
				Policy: PolicyRead,
			},
		},
	},
	EnterprisePolicyRules: EnterprisePolicyRules{
		Namespaces: []*NamespaceRule{
			{
				Namespace: "foo",
				PolicyRules: PolicyRules{
					ACL: PolicyWrite,
					Nodes: []*NodeRule{
						{
							Name:   "baz",
							Policy: PolicyRead,
						},
					},
					NodePrefixes: []*NodeRule{
						{
							Name:   "",
							Policy: PolicyDeny,
						},
					},
					Identities: []*IdentityRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					IdentityPrefixes: []*IdentityRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Services: []*ServiceRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					ServicePrefixes: []*ServiceRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Keys: []*KeyRule{
						{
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
						{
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
						{
							Node:   "baz",
							Policy: PolicyWrite,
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
				Namespace: "bar",
				PolicyRules: PolicyRules{
					ACL: PolicyWrite,
					Nodes: []*NodeRule{
						{
							Name:   "baz",
							Policy: PolicyRead,
						},
					},
					NodePrefixes: []*NodeRule{
						{
							Name:   "",
							Policy: PolicyDeny,
						},
					},
					Identities: []*IdentityRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					IdentityPrefixes: []*IdentityRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Services: []*ServiceRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					ServicePrefixes: []*ServiceRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Keys: []*KeyRule{
						{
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
						{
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
						{
							Node:   "baz",
							Policy: PolicyWrite,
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
		Partitions: []*PartitionRule{
			{
				Partition: "foo",
				PolicyRules: PolicyRules{
					ACL: PolicyWrite,
					Nodes: []*NodeRule{
						{
							Name:   "baz",
							Policy: PolicyRead,
						},
					},
					NodePrefixes: []*NodeRule{
						{
							Name:   "",
							Policy: PolicyDeny,
						},
					},
					Identities: []*IdentityRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					IdentityPrefixes: []*IdentityRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Services: []*ServiceRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					ServicePrefixes: []*ServiceRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Keys: []*KeyRule{
						{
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
						{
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
						{
							Node:   "baz",
							Policy: PolicyWrite,
						},
					},
					SessionPrefixes: []*SessionRule{
						{
							Node:   "",
							Policy: PolicyRead,
						},
					},
				},
				Namespaces: []*NamespaceRule{
					{
						Namespace: "bar",
						PolicyRules: PolicyRules{
							ACL: PolicyWrite,
							Nodes: []*NodeRule{
								{
									Name:   "baz",
									Policy: PolicyRead,
								},
							},
							NodePrefixes: []*NodeRule{
								{
									Name:   "",
									Policy: PolicyDeny,
								},
							},
							Identities: []*IdentityRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							IdentityPrefixes: []*IdentityRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Services: []*ServiceRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							ServicePrefixes: []*ServiceRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Keys: []*KeyRule{
								{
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
								{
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
								{
									Node:   "baz",
									Policy: PolicyWrite,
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
						Namespace: "baz",
						PolicyRules: PolicyRules{
							ACL: PolicyWrite,
							Nodes: []*NodeRule{
								{
									Name:   "baz",
									Policy: PolicyRead,
								},
							},
							NodePrefixes: []*NodeRule{
								{
									Name:   "",
									Policy: PolicyDeny,
								},
							},
							Identities: []*IdentityRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							IdentityPrefixes: []*IdentityRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Services: []*ServiceRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							ServicePrefixes: []*ServiceRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Keys: []*KeyRule{
								{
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
								{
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
								{
									Node:   "baz",
									Policy: PolicyWrite,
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
			},
		},
		PartitionPrefixes: []*PartitionRule{
			{
				Partition: "bar",
				PolicyRules: PolicyRules{
					ACL: PolicyWrite,
					Nodes: []*NodeRule{
						{
							Name:   "baz",
							Policy: PolicyRead,
						},
					},
					NodePrefixes: []*NodeRule{
						{
							Name:   "",
							Policy: PolicyDeny,
						},
					},
					Identities: []*IdentityRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					IdentityPrefixes: []*IdentityRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Services: []*ServiceRule{
						{
							Name:       "baz",
							Policy:     PolicyWrite,
							Intentions: PolicyWrite,
						},
					},
					ServicePrefixes: []*ServiceRule{
						{
							Name:       "",
							Policy:     PolicyRead,
							Intentions: PolicyDeny,
						},
					},
					Keys: []*KeyRule{
						{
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
						{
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
						{
							Node:   "baz",
							Policy: PolicyWrite,
						},
					},
					SessionPrefixes: []*SessionRule{
						{
							Node:   "",
							Policy: PolicyRead,
						},
					},
				},
				Namespaces: []*NamespaceRule{
					{
						Namespace: "baz",
						PolicyRules: PolicyRules{
							ACL: PolicyWrite,
							Nodes: []*NodeRule{
								{
									Name:   "baz",
									Policy: PolicyRead,
								},
							},
							NodePrefixes: []*NodeRule{
								{
									Name:   "",
									Policy: PolicyDeny,
								},
							},
							Identities: []*IdentityRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							IdentityPrefixes: []*IdentityRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Services: []*ServiceRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							ServicePrefixes: []*ServiceRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Keys: []*KeyRule{
								{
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
								{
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
								{
									Node:   "baz",
									Policy: PolicyWrite,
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
						Namespace: "zoo",
						PolicyRules: PolicyRules{
							ACL: PolicyWrite,
							Nodes: []*NodeRule{
								{
									Name:   "baz",
									Policy: PolicyRead,
								},
							},
							NodePrefixes: []*NodeRule{
								{
									Name:   "",
									Policy: PolicyDeny,
								},
							},
							Identities: []*IdentityRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							IdentityPrefixes: []*IdentityRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Services: []*ServiceRule{
								{
									Name:       "baz",
									Policy:     PolicyWrite,
									Intentions: PolicyWrite,
								},
							},
							ServicePrefixes: []*ServiceRule{
								{
									Name:       "",
									Policy:     PolicyRead,
									Intentions: PolicyDeny,
								},
							},
							Keys: []*KeyRule{
								{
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
								{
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
								{
									Node:   "baz",
									Policy: PolicyWrite,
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
			},
		},
	},
}

func TestPolicySourceParseEnt(t *testing.T) {
	type policyTest struct {
		Rules           string
		PolicyNamespace string
		PolicyPartition string
		Expected        *Policy
		SkipExpected    bool
		Err             string
	}

	cases := map[string]policyTest{
		"All-The-Rules": {
			Rules:    allTheRules,
			Expected: allTheRulesPolicy,
		},
		"Invalid-Sentinel": {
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
		"Invalid-Sentinel-Namespace": {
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
		"Invalid-Sentinel-Namespace-Prefix": {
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
		"Implicit-Namespace": {
			Rules:           `acl = "write"`,
			PolicyNamespace: "foo",
			Expected: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{
						{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								ACL: "write",
							},
						},
					},
				},
			},
		},
		"Implicit-Partition": {
			Rules:           `acl = "write"`,
			PolicyPartition: "foo",
			Expected: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "foo",
							PolicyRules: PolicyRules{
								ACL: "write",
							},
						},
					},
				},
			},
		},
		"Implicit-Partition-and-Namespace": {
			Rules:           `acl = "write"`,
			PolicyPartition: "foo",
			PolicyNamespace: "bar",
			Expected: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "foo",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										ACL: "write",
									},
								},
							},
						},
					},
				},
			},
		},
		"Implicit-Partition-Explicit-Namespace": {
			Rules:           `namespace "bar" { acl = "write" }`,
			PolicyPartition: "foo",
			Expected: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{
						{
							Partition: "foo",
							Namespaces: []*NamespaceRule{
								{
									Namespace: "bar",
									PolicyRules: PolicyRules{
										ACL: "write",
									},
								},
							},
						},
					},
				},
			},
		},
		"Operator-in-Namespace": {
			Rules: `namespace "foo" { operator = "read"}`,
			Err:   "operator rules are not allowed in namespaced policies",
		},
		"Operator-in-Implicit-Namespace": {
			Rules:           `operator = "read"`,
			PolicyNamespace: "foo",
			Err:             "operator rules are not allowed in namespaced policies",
		},
		"Operator-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { operator = "read"}`,
			Err:   "operator rules are not allowed in namespaced policies",
		},
		"Mesh-in-Namespace": {
			Rules: `namespace "foo" { mesh = "read"}`,
			Err:   "mesh rules are not allowed in namespaced policies",
		},
		"Mesh-in-Implicit-Namespace": {
			Rules:           `mesh = "read"`,
			PolicyNamespace: "foo",
			Err:             "mesh rules are not allowed in namespaced policies",
		},
		"Mesh-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { mesh = "read"}`,
			Err:   "mesh rules are not allowed in namespaced policies",
		},
		"Peering-in-Namespace": {
			Rules: `namespace "foo" { peering = "read"}`,
			Err:   "peering rules are not allowed in namespaced policies",
		},
		"Peering-in-Implicit-Namespace": {
			Rules:           `peering = "read"`,
			PolicyNamespace: "foo",
			Err:             "peering rules are not allowed in namespaced policies",
		},
		"Peering-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { peering = "read"}`,
			Err:   "peering rules are not allowed in namespaced policies",
		},
		"Keyring-in-Namespace": {
			Rules: `namespace "foo" { keyring = "read"}`,
			Err:   "keyring rules are not allowed in namespaced policies",
		},
		"Keyring-in-Implicit-Namespace": {
			Rules:           `keyring = "read"`,
			PolicyNamespace: "foo",
			Err:             "keyring rules are not allowed in namespaced policies",
		},
		"Keyring-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { keyring = "read"}`,
			Err:   "keyring rules are not allowed in namespaced policies",
		},
		"Event-in-Namespace": {
			Rules: `namespace "foo" { event "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"Event-in-Implicit-Namespace": {
			Rules:           `event "foo" { policy = "read" }`,
			PolicyNamespace: "foo",
			Err:             "event rules are not allowed in namespaced policies",
		},
		"Event-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { event "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"Event-Prefix-in-Namespace": {
			Rules: `namespace "foo" { event_prefix "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"Event-Prefix-in-Implicit-Namespace": {
			Rules:           `event_prefix "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "event rules are not allowed in namespaced policies",
		},
		"Event-Prefix-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { event_prefix "foo" { policy = "read"}}`,
			Err:   "event rules are not allowed in namespaced policies",
		},
		"PreparedQuery-in-Namespace": {
			Rules: `namespace "foo" { query "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-in-Implicit-Namespace": {
			Rules:           `query "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { query "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-Prefix-in-Namespace": {
			Rules: `namespace "foo" { query_prefix "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-Prefix-in-Implicit-Namespace": {
			Rules:           `query_prefix "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "prepared query rules are not allowed in namespaced policies",
		},
		"PreparedQuery-Prefix-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { query_prefix "foo" { policy = "read"}}`,
			Err:   "prepared query rules are not allowed in namespaced policies",
		},
		"Agent-in-Namespace": {
			Rules: `namespace "foo" { agent "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"Agent-in-Implicit-Namespace": {
			Rules:           `agent "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "agent rules are not allowed in namespaced policies",
		},
		"Agent-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { agent "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"Agent-Prefix-in-Namespace": {
			Rules: `namespace "foo" { agent_prefix "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"Agent-Prefix-in-Implicit-Namespace": {
			Rules:           `agent_prefix "foo" { policy = "read"}`,
			PolicyNamespace: "foo",
			Err:             "agent rules are not allowed in namespaced policies",
		},
		"Agent-Prefix-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { agent_prefix "foo" { policy = "read"}}`,
			Err:   "agent rules are not allowed in namespaced policies",
		},
		"NodeWrite-in-Namespace": {
			Rules: `namespace "foo" { node "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-in-Implicit-Namespace": {
			Rules:           `node "foo" { policy = "write"}`,
			PolicyNamespace: "foo",
			Err:             "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { node "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-Prefix-in-Namespace": {
			Rules: `namespace "foo" { node_prefix "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-Prefix-in-Implicit-Namespace": {
			Rules:           `node_prefix "foo" { policy = "write"}`,
			PolicyNamespace: "foo",
			Err:             "namespace policies may not grant write privileges to nodes",
		},
		"NodeWrite-Prefix-in-Namespace-Prefix": {
			Rules: `namespace_prefix "foo" { node_prefix "foo" { policy = "write"}}`,
			Err:   "namespace policies may not grant write privileges to nodes",
		},
		"Namespace-Prefix-in-Implicit-Namespace": {
			Rules:           `namespace_prefix "foo" { acl = "write" }`,
			PolicyNamespace: "foo",
			Err:             "Invalid policy rules: namespaced policy cannot use namespace_prefix rules",
		},
		"Other-Namespace-in-Implicit-Namespace": {
			Rules:           `namespace "bar" { acl = "write"}`,
			PolicyNamespace: "foo",
			Err:             "Invalid policy rules: namespaced policy cannot define rules for other namespaces",
		},
		"Keyring-in-Implicit-Partition": {
			Rules:           `keyring = "read"`,
			PolicyPartition: "foo",
			Err:             "keyring rules are not allowed in partitioned policies",
		},
		"Keyring-in-Partition-Prefix": {
			Rules: `partition_prefix "foo" { keyring = "read"}`,
			Err:   "keyring rules are not allowed in partitioned policies",
		},
		"Operator-in-Partition": {
			Rules: `partition "foo" { operator = "read"}`,
			Err:   "operator rules are not allowed in partitioned policies",
		},
		"Operator-in-Implicit-Partition": {
			Rules:           `operator = "read"`,
			PolicyPartition: "foo",
			Err:             "operator rules are not allowed in partitioned policies",
		},
		"Operator-in-Partition-Prefix": {
			Rules: `partition_prefix "foo" { operator = "read"}`,
			Err:   "operator rules are not allowed in partitioned policies",
		},
		"Partition-Prefix-in-Implicit-Partition": {
			Rules:           `partition_prefix "foo" { acl = "write" }`,
			PolicyPartition: "foo",
			Err:             "Invalid policy rules: partitioned policy cannot use partition_prefix rules",
		},
		"Other-Partition-in-Implicit-Partition": {
			Rules:           `partition "bar" { acl = "write"}`,
			PolicyPartition: "foo",
			Err:             "Invalid policy rules: partitioned policy cannot define rules for other partitions",
		},
		"Namespace-Prefix-in-Implicit-Namespace-in-same-Partition": {
			Rules:           `partition "foo" { namespace_prefix "bar" { acl = "write" } }`,
			PolicyPartition: "foo",
			PolicyNamespace: "baz",
			Err:             "Invalid policy rules: namespaced policy cannot use namespace_prefix rules",
		},
		"Other-Namespace-in-Implicit-Namespace-in-same-Partition": {
			Rules:           `partition "foo" { namespace "bar" { acl = "write"} }`,
			PolicyPartition: "foo",
			PolicyNamespace: "baz",
			Err:             "Invalid policy rules: namespaced policy cannot define rules for other namespaces",
		},
		"Namespace-Prefix-in-Implicit-Namespace-in-different-Partition": {
			Rules:           `partition "foo" { namespace_prefix "bar" { acl = "write" } }`,
			PolicyNamespace: "baz",
			Err:             "Invalid policy rules: partitioned policy cannot define rules for other partitions",
		},
		"Other-Namespace-in-Implicit-Namespace-in-different-Partition": {
			Rules:           `partition "foo" { namespace "bar" { acl = "write"} }`,
			PolicyNamespace: "baz",
			Err:             "Invalid policy rules: partitioned policy cannot define rules for other partitions",
		},
	}

	// Now create a big set of cross-partition and cross-namespace policy and
	// rules and validate we correctly fail or pass these constructions.
	var (
		testPartitions = []string{"default", "alpha", "beta"}
		testNamespaces = []string{"default", "foo", "bar"}
		rulePartitions = append([]string{"*", ""}, testPartitions...)
		ruleNamespaces = append([]string{"*", ""}, testNamespaces...)
	)
	for _, policyAP := range testPartitions {
		for _, policyNS := range testNamespaces {
			policyIdent := fmt.Sprintf("(%s/%s)", policyAP, policyNS)
			for _, rulesAP := range rulePartitions {
				for _, rulesNS := range ruleNamespaces {
					rulesIdent := fmt.Sprintf("(%s/%s)", rulesAP, rulesNS)
					testName := "validate generated policy " + policyIdent + " with acl=write in " + rulesIdent

					rules := `acl = "write"`
					if rulesNS == "*" {
						rules = fmt.Sprintf(`namespace_prefix "" { %s }`, rules)
					} else if rulesNS != "" {
						rules = fmt.Sprintf(`namespace %q { %s }`, rulesNS, rules)
					}
					if rulesAP == "*" {
						rules = fmt.Sprintf(`partition_prefix "" { %s }`, rules)
					} else if rulesAP != "" {
						rules = fmt.Sprintf(`partition %q { %s }`, rulesAP, rules)
					}

					orDefault := func(base, def string) string {
						if base == "" {
							return def
						}
						return base
					}

					effRulesAP := orDefault(rulesAP, policyAP)
					effRulesNS := orDefault(rulesNS, policyNS)

					expectErr := ""
					switch {
					case policyAP == "default" && policyNS == "default":

					case (policyAP != "default" || policyNS != "default") && rulesAP == "*":
						expectErr = `Invalid policy rules: partitioned policy cannot use partition_prefix rules`

					case effRulesAP != policyAP:
						expectErr = `Invalid policy rules: partitioned policy cannot define rules for other partitions`

					case policyNS != "default" && rulesNS == "*":
						expectErr = `Invalid policy rules: namespaced policy cannot use namespace_prefix rules`

					case policyNS == "default":

					case effRulesNS != policyNS:
						expectErr = `Invalid policy rules: namespaced policy cannot define rules for other namespaces`
					}

					cases[testName] = policyTest{
						Rules:           rules,
						PolicyPartition: policyAP,
						PolicyNamespace: policyNS,
						SkipExpected:    true,
						Err:             expectErr,
					}
				}
			}
		}
	}

	for name, tc := range cases {
		name := name
		tc := tc
		t.Run(name, func(t *testing.T) {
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
			var entMeta *EnterprisePolicyMeta
			if tc.PolicyNamespace != "" || tc.PolicyPartition != "" {
				entMeta = &EnterprisePolicyMeta{
					Namespace: tc.PolicyNamespace,
					Partition: tc.PolicyPartition,
				}
			}

			actual, err := NewPolicyFromSource(tc.Rules, entConf, entMeta)
			if tc.Err != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.Err)
			} else {
				require.NoError(t, err)
				require.NotNil(t, actual)
				if !tc.SkipExpected {
					require.Equal(t, tc.Expected, actual)
				}
			}
		})
	}
}

func TestEnterprise_DecodeRules(t *testing.T) {
	type testcase struct {
		partition string
		namespace string
		rules     string
		expect    *Policy
		expectErr string
	}
	conf := &Config{
		WildcardName: "*",
		EnterpriseConfig: EnterpriseConfig{
			DefaultNamespaceName:  "default",
			WildcardNamespaceName: "*",
			DefaultPartitionName:  "default",
		},
	}

	run := func(t *testing.T, tc testcase) {
		meta := &EnterprisePolicyMeta{
			Partition: tc.partition,
			Namespace: tc.namespace,
		}

		got, err := decodeRules(tc.rules, conf, meta)
		if tc.expectErr == "" {
			require.NoError(t, err)
			require.Equal(t, tc.expect, got)
		} else {
			testutil.RequireErrorContains(t, err, tc.expectErr)
		}
	}

	cases := map[string]testcase{
		"ap-default-ns-foo-with-ap-alpha-ns-default-rule": {
			partition: "default",
			namespace: "foo",
			rules: `
				partition "alpha" {
					namespace "default" {
						acl = "write"
					}
				} `,
			expectErr: `Invalid policy rules: partitioned policy cannot define rules for other partitions`,
		},
		"ap-default-ns-foo-with-ap-alpha-ns-foo-rule": {
			partition: "default",
			namespace: "foo",
			rules: `
				partition "alpha" {
					namespace "foo" {
						acl = "write"
					}
				} `,
			expectErr: `Invalid policy rules: partitioned policy cannot define rules for other partitions`,
		},
		"ap-alpha-ns-default-with-ap-default-ns-default-rule": {
			partition: "alpha",
			namespace: "default",
			rules: `
				partition "default" {
					namespace "default" {
						acl = "write"
					}
				} `,
			expectErr: `Invalid policy rules: partitioned policy cannot define rules for other partitions`,
		},
		"ap-alpha-ns-foo-with-ap-default-ns-foo-rule": {
			partition: "alpha",
			namespace: "foo",
			rules: `
				partition "default" {
					namespace "foo" {
						acl = "write"
					}
				} `,
			expectErr: `Invalid policy rules: partitioned policy cannot define rules for other partitions`,
		},
		"node-identity-synthetic-policy-ap-default-ns-default": {
			partition: "default",
			namespace: "default",
			rules: `
				partition "default" {
					namespace "default" {
						node "mynode" {
							policy = "write"
						}
					}

					namespace_prefix "" {
						service_prefix "" {
							policy = "read"
						}
					}
				} `,
			expect: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{{
						Partition: "default",
						Namespaces: []*NamespaceRule{{
							Namespace: "default",
							PolicyRules: PolicyRules{
								Nodes: []*NodeRule{{
									Name: "mynode", Policy: "write",
								}},
							},
						}},
						NamespacePrefixes: []*NamespaceRule{{
							Namespace: "",
							PolicyRules: PolicyRules{
								ServicePrefixes: []*ServiceRule{{
									Name: "", Policy: "read",
								}},
							},
						}},
					}},
				},
			},
		},
		"service-identity-synthetic-policy-ap-implicit-ns-implicit-OSS": {
			partition: "default",
			namespace: "default",
			rules: `
				service "service2" {
					policy = "write"
				}
				service "service2-sidecar-proxy" {
					policy = "write"
				}
				service_prefix "" {
					policy = "read"
				}
				node_prefix "" {
					policy = "read"
				} `,
			expect: &Policy{
				PolicyRules: PolicyRules{
					NodePrefixes: []*NodeRule{{
						Name: "", Policy: "read",
					}},
					Services: []*ServiceRule{
						{Name: "service2", Policy: "write"},
						{Name: "service2-sidecar-proxy", Policy: "write"},
					},
					ServicePrefixes: []*ServiceRule{{
						Name: "", Policy: "read",
					}},
				},
			},
		},
		"service-identity-synthetic-policy-ap-implicit-and-not-default-ns-implicit": {
			partition: "bar",
			namespace: "default",
			rules: `
				service "service2" {
					policy = "write"
				}
				service "service2-sidecar-proxy" {
					policy = "write"
				}
				service_prefix "" {
					policy = "read"
				}
				node_prefix "" {
					policy = "read"
				} `,
			expect: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{{
						Partition: "bar",
						PolicyRules: PolicyRules{
							NodePrefixes: []*NodeRule{{
								Name: "", Policy: "read",
							}},
							Services: []*ServiceRule{
								{Name: "service2", Policy: "write"},
								{Name: "service2-sidecar-proxy", Policy: "write"},
							},
							ServicePrefixes: []*ServiceRule{{
								Name: "", Policy: "read",
							}},
						},
					}},
				},
			},
		},
		"service-identity-synthetic-policy-ap-implicit-ns-implicit-and-not-default": {
			partition: "default",
			namespace: "foo",
			rules: `
				service "service2" {
					policy = "write"
				}
				service "service2-sidecar-proxy" {
					policy = "write"
				}
				service_prefix "" {
					policy = "read"
				}
				node_prefix "" {
					policy = "read"
				} `,
			expect: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{{
						Namespace: "foo",
						PolicyRules: PolicyRules{
							NodePrefixes: []*NodeRule{{
								Name: "", Policy: "read",
							}},
							Services: []*ServiceRule{
								{Name: "service2", Policy: "write"},
								{Name: "service2-sidecar-proxy", Policy: "write"},
							},
							ServicePrefixes: []*ServiceRule{{
								Name: "", Policy: "read",
							}},
						},
					}},
				},
			},
		},
		"service-identity-synthetic-policy-ap-implicit-and-not-defaultns-implicit-and-not-default": {
			partition: "bar",
			namespace: "foo",
			rules: `
				service "service2" {
					policy = "write"
				}
				service "service2-sidecar-proxy" {
					policy = "write"
				}
				service_prefix "" {
					policy = "read"
				}
				node_prefix "" {
					policy = "read"
				} `,
			expect: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{{
						Partition: "bar",
						Namespaces: []*NamespaceRule{{
							Namespace: "foo",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{{
									Name: "", Policy: "read",
								}},
								Services: []*ServiceRule{
									{Name: "service2", Policy: "write"},
									{Name: "service2-sidecar-proxy", Policy: "write"},
								},
								ServicePrefixes: []*ServiceRule{{
									Name: "", Policy: "read",
								}},
							},
						}},
					}},
				},
			},
		},
		"service-identity-synthetic-policy-ap-implicit-ns-default-pre-1.11": {
			partition: "default",
			namespace: "default",
			rules: `
				namespace "default" {
					service "service2" {
						policy = "write"
					}
					service "service2-sidecar-proxy" {
						policy = "write"
					}
					service_prefix "" {
						policy = "read"
					}
					node_prefix "" {
						policy = "read"
					}
				} `,
			expect: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Namespaces: []*NamespaceRule{{
						Namespace: "default",
						PolicyRules: PolicyRules{
							NodePrefixes: []*NodeRule{{
								Name: "", Policy: "read",
							}},
							Services: []*ServiceRule{
								{Name: "service2", Policy: "write"},
								{Name: "service2-sidecar-proxy", Policy: "write"},
							},
							ServicePrefixes: []*ServiceRule{{
								Name: "", Policy: "read",
							}},
						},
					}},
				},
			},
		},
		"service-identity-synthetic-policy-ap-default-ns-default": {
			partition: "default",
			namespace: "default",
			rules: `
				partition "default" {
					namespace "default" {
						service "service2" {
							policy = "write"
						}
						service "service2-sidecar-proxy" {
							policy = "write"
						}
						service_prefix "" {
							policy = "read"
						}
						node_prefix "" {
							policy = "read"
						}
					}
				} `,
			expect: &Policy{
				EnterprisePolicyRules: EnterprisePolicyRules{
					Partitions: []*PartitionRule{{
						Partition: "default",
						Namespaces: []*NamespaceRule{{
							Namespace: "default",
							PolicyRules: PolicyRules{
								NodePrefixes: []*NodeRule{{
									Name: "", Policy: "read",
								}},
								Services: []*ServiceRule{
									{Name: "service2", Policy: "write"},
									{Name: "service2-sidecar-proxy", Policy: "write"},
								},
								ServicePrefixes: []*ServiceRule{{
									Name: "", Policy: "read",
								}},
							},
						}},
					}},
				},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
