//go:build consulent

package dns

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/discovery"
)

// canonicalNameForResult returns the canonical name for a discovery result.
func canonicalNameForResult(result *discovery.Result, domain string) string {
	switch result.Type {
	case discovery.ResultTypeService:
		return fmt.Sprintf("%s.%s.%s.%s.%s", result.Target, "service", acl.NamespaceOrDefault(result.Tenancy.Namespace), result.Tenancy.Datacenter, domain)
	case discovery.ResultTypeNode:
		if result.Tenancy.PeerName != "" {
			// We must return a more-specific DNS name for peering so
			// that there is no ambiguity with lookups.
			// Nodes are always registered in the default namespace, so
			// the `.ns` qualifier is not required.
			return fmt.Sprintf("%s.node.%s.peer.%s.ap.%s",
				result.Target,
				result.Tenancy.PeerName,
				acl.PartitionOrDefault(result.Tenancy.Namespace),
				domain)
		}
		// Return a simpler format for non-peering nodes.
		return fmt.Sprintf("%s.node.%s.%s", result.Target, result.Tenancy.Datacenter, domain)
	case discovery.ResultTypeWorkload:
		// TODO (v2-dns): it doesn't appear this is being used to return a result. Need to investigate and refactor.
		if result.PortName != "" {
			return fmt.Sprintf("%s.port.%s.workload.%s", result.PortName, result.Target, domain)
		}
		return fmt.Sprintf("%s.workload.%s", result.Target, domain)
	}
	return ""
}
