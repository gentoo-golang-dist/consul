// +build consulent

package connect

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
)

// GetEnterpriseMeta will synthesize an EnterpriseMeta struct from the SpiffeIDService
// In enterprise this just maps the spiffe id's Namespace into the EnterpriseMeta struct.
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

	// TODO(rb)(partitions): after the default partition name in ENT stops being emptystring, this conditional can go away
	if ap := id.PartitionOrDefault(); ap != "" {
		return "/ap/" + ap + path
	}
	return path
}
