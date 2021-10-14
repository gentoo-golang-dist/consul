// +build consulent

package connect

import (
	"fmt"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"

	"github.com/hashicorp/consul/proto/pbpartition"
)

// GetEnterpriseMeta will synthesize an EnterpriseMeta struct from the SpiffeIDAgent
// In enterprise this maps the spiffe id's Namespace and Partition into the EnterpriseMeta struct.
// This function will never return nil.
func (id SpiffeIDAgent) GetEnterpriseMeta() *structs.EnterpriseMeta {
	return &structs.EnterpriseMeta{
		Partition: id.Partition,
		Namespace: acl.DefaultNamespaceName,
	}
}

func (id SpiffeIDAgent) uriPath() string {
	path := fmt.Sprintf("/agent/client/dc/%s/id/%s", id.Datacenter, id.Agent)
	if ap := id.PartitionOrDefault(); ap != "" && ap != pbpartition.DefaultName {
		return "/ap/" + ap + path
	}
	return path
}
