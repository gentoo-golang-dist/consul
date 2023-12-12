//go:build consulent

package structs

import (
	_ "embed"
)

//go:embed acltemplatedpolicy/policies/ent/service.hcl
var ACLTemplatedPolicyService string

//go:embed acltemplatedpolicy/policies/ent/node.hcl
var ACLTemplatedPolicyNode string

//go:embed acltemplatedpolicy/policies/ent/dns.hcl
var ACLTemplatedPolicyDNS string

//go:embed acltemplatedpolicy/policies/ent/nomad-server.hcl
var ACLTemplatedPolicyNomadServer string

//go:embed acltemplatedpolicy/policies/ent/workload-identity.hcl
var ACLTemplatedPolicyWorkloadIdentity string

//go:embed acltemplatedpolicy/policies/ent/api-gateway.hcl
var ACLTemplatedPolicyAPIGateway string

//go:embed acltemplatedpolicy/policies/ent/nomad-client.hcl
var ACLTemplatedPolicyNomadClient string

func (t *ACLToken) TemplatedPolicyList() []*ACLTemplatedPolicy {
	if len(t.TemplatedPolicies) == 0 {
		return nil
	}

	out := make([]*ACLTemplatedPolicy, 0, len(t.TemplatedPolicies))
	for _, n := range t.TemplatedPolicies {
		out = append(out, n.Clone())
	}
	return out
}

func (t *ACLRole) TemplatedPolicyList() []*ACLTemplatedPolicy {
	if len(t.TemplatedPolicies) == 0 {
		return nil
	}

	out := make([]*ACLTemplatedPolicy, 0, len(t.TemplatedPolicies))
	for _, n := range t.TemplatedPolicies {
		out = append(out, n.Clone())
	}
	return out
}
