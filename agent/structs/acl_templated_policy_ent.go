//go:build consulent
// +build consulent

package structs

import "github.com/hashicorp/consul/acl"

const (
	ACLTemplatedPolicyService = `
partition "{{.Partition}}" {
	namespace "{{.Namespace}}" {
		service "{{.Name}}" {
			policy = "write"
		}
		service "{{.Name}}-sidecar-proxy" {
			policy = "write"
		}
		service_prefix "" {
			policy = "read"
		}
		node_prefix "" {
			policy = "read"
		}
	}
}`

	// A typical Consul node requires two permissions for itself.
	// node:write
	//    - register itself in the catalog
	//    - update its network coordinates
	//    - potentially used to delete services during anti-entropy
	// service:read
	//    - used during anti-entropy to discover all services that
	//      are registered to the node. That way the node can diff
	//      its local state against an accurate depiction of the
	//      remote state.
	ACLTemplatedPolicyNode = `
partition "{{.Partition}}" {
	namespace "default" {
		node "{{.Name}}" {
			policy = "write"
		}
	}

	namespace_prefix "" {
		service_prefix "" {
			policy = "read"
		}
	}
}`

	ACLTemplatedPolicyDNS = `
partition_prefix "" {
	namespace_prefix "" {
		node_prefix "" {
			policy = "read"
		}
		service_prefix "" {
			policy = "read"
		}
		query_prefix "" {
			policy = "read"
		}
	}
}`
)

func (t *ACLToken) TemplatedPolicyList() []*ACLTemplatedPolicy {
	if len(t.TemplatedPolicies) == 0 || t.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return nil
	}

	out := make([]*ACLTemplatedPolicy, 0, len(t.TemplatedPolicies))
	for _, n := range t.TemplatedPolicies {
		out = append(out, n.Clone())
	}
	return out
}

func (t *ACLRole) TemplatedPolicyList() []*ACLTemplatedPolicy {
	if len(t.TemplatedPolicies) == 0 || t.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return nil
	}

	out := make([]*ACLTemplatedPolicy, 0, len(t.TemplatedPolicies))
	for _, n := range t.TemplatedPolicies {
		out = append(out, n.Clone())
	}
	return out
}
