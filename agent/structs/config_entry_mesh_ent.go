//go:build consulent
// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
)

func (e *MeshConfigEntry) validateEnterpriseMeta() error {
	if e.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return fmt.Errorf("invalid namespace %q, cluster can only be set globally "+
			"through the default namespace", e.Namespace)
	}

	peerThroughMeshGatewaysIsEnabled := e.Peering != nil && e.Peering.PeerThroughMeshGateways
	if peerThroughMeshGatewaysIsEnabled && e.PartitionOrDefault() != acl.DefaultPartitionName {
		return fmt.Errorf("invalid partition %q, enabling \"PeerThroughMeshGateways\" can "+
			"only be enabled in the default partition", e.Partition)
	}

	return nil
}
