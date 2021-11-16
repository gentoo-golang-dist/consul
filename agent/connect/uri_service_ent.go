//go:build consulent
// +build consulent

package connect

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
)

// GetEnterpriseMeta will synthesize an EnterpriseMeta struct from the SpiffeIDService
// In enterprise this maps the spiffe id's Namespace and Partition into the EnterpriseMeta struct.
// This function will never return nil.
func (id SpiffeIDService) GetEnterpriseMeta() *structs.EnterpriseMeta {
	return &structs.EnterpriseMeta{
		Namespace: id.Namespace,
		Partition: id.Partition,
	}
}

func (id SpiffeIDService) uriPath() string {
	path := fmt.Sprintf("/ns/%s/dc/%s/svc/%s",
		id.NamespaceOrDefault(),
		id.Datacenter,
		id.Service,
	)

	if ap := id.PartitionOrDefault(); ap != "" && ap != pbpartition.DefaultName {
		return "/ap/" + ap + path
	}
	return path
}
