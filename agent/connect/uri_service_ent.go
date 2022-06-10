//go:build consulent
// +build consulent

package connect

import (
	"github.com/hashicorp/consul/acl"
)

// GetEnterpriseMeta will synthesize an EnterpriseMeta struct from the SpiffeIDService
// In enterprise this maps the spiffe id's Namespace and Partition into the EnterpriseMeta struct.
// This function will never return nil.
func (id SpiffeIDService) GetEnterpriseMeta() *acl.EnterpriseMeta {
	return &acl.EnterpriseMeta{
		Namespace: id.Namespace,
		Partition: id.Partition,
	}
}

func (id SpiffeIDService) PartitionOrDefault() string {
	return acl.PartitionOrDefault(id.Partition)
}
