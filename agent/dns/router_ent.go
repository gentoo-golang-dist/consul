//go:build consulent

package dns

import (
	"fmt"

	"github.com/hashicorp/consul/agent/discovery"
)

// canonicalNameForResult returns the canonical name for a discovery result.
func canonicalNameForResult(result *discovery.Result, domain string) string {
	switch result.Type {
	case discovery.ResultTypeService:
		return fmt.Sprintf("%s.%s.%s.%s.%s", result.Target, "service", result.Tenancy.EnterpriseMeta.NamespaceOrDefault(), result.Tenancy.Datacenter, domain)
	case discovery.ResultTypeNode:
		if result.Tenancy.PeerName != "" {
			// We must return a more-specific DNS name for peering so
			// that there is no ambiguity with lookups.
			// Nodes are always registered in the default namespace, so
			// the `.ns` qualifier is not required.
			return fmt.Sprintf("%s.node.%s.peer.%s.ap.%s",
				result.Target,
				result.Tenancy.PeerName,
				result.Tenancy.EnterpriseMeta.PartitionOrDefault(),
				domain)
		}
		// Return a simpler format for non-peering nodes.
		return fmt.Sprintf("%s.node.%s.%s", result.Target, result.Tenancy.Datacenter, domain)
	case discovery.ResultTypeWorkload:
		return fmt.Sprintf("%s.workload.%s", result.Target, domain)
	}
	return ""
}
