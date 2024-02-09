//go:build consulent

package dns

import (
	"fmt"
	"github.com/hashicorp/consul/internal/resource"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/discovery"
)

// canonicalNameForResult returns the canonical name for a discovery result.
func canonicalNameForResult(resultType discovery.ResultType, target, domain string,
	tenancy discovery.ResultTenancy, portName string) string {
	switch resultType {
	case discovery.ResultTypeService:
		return fmt.Sprintf("%s.%s.%s.%s.%s", target, "service", acl.NamespaceOrDefault(tenancy.Namespace), tenancy.Datacenter, domain)
	case discovery.ResultTypeNode:
		if tenancy.PeerName != "" {
			// We must return a more-specific DNS name for peering so
			// that there is no ambiguity with lookups.
			// Nodes are always registered in the default namespace, so
			// the `.ns` qualifier is not required.
			return fmt.Sprintf("%s.node.%s.peer.%s.ap.%s",
				target,
				tenancy.PeerName,
				acl.PartitionOrDefault(tenancy.Namespace),
				domain)
		}
		// Return a simpler format for non-peering nodes.
		return fmt.Sprintf("%s.node.%s.%s", target, tenancy.Datacenter, domain)
	case discovery.ResultTypeWorkload:
		// TODO (v2-dns): it doesn't appear this is being used to return a result. Need to investigate and refactor.
		if portName != "" {
			return fmt.Sprintf("%s.port.%s.workload.%s", portName, target, domain)
		}
		return fmt.Sprintf("%s.workload.%s", target, domain)
	}
	return ""
}

// getDefaultPartitionName returns the default partition name.
func getDefaultPartitionName() string {
	return resource.DefaultPartitionName
}
