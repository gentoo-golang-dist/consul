//go:build consulent
// +build consulent

package connect

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

// GetEnterpriseMeta will synthesize an EnterpriseMeta struct from the SpiffeIDAgent
// In enterprise this maps the spiffe id's Namespace and Partition into the EnterpriseMeta struct.
// This function will never return nil.
func (id SpiffeIDMeshGateway) GetEnterpriseMeta() *acl.EnterpriseMeta {
	return structs.DefaultEnterpriseMetaInPartition(id.Partition)
}

func (id SpiffeIDMeshGateway) uriPath() string {
	path := fmt.Sprintf("/gateway/mesh/dc/%s", id.Datacenter)
	if ap := id.PartitionOrDefault(); ap != "" && ap != pbpartition.DefaultName {
		return "/ap/" + ap + path
	}
	return path
}
