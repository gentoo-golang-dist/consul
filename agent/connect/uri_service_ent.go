// +build consulent

package connect

import (
	"github.com/hashicorp/consul/agent/structs"
)

// GetEnterpriseMeta will synthesize an EnterpriseMeta struct from the SpiffeIDService
// In enterprise this just maps the spiffe id's Namespace into the EnterpriseMeta struct.
// This function will never return nil.
func (id *SpiffeIDService) GetEnterpriseMeta() *structs.EnterpriseMeta {
	return &structs.EnterpriseMeta{Namespace: id.Namespace}
}
