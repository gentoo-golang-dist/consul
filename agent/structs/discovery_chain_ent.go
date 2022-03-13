//go:build consulent
// +build consulent

package structs

import "github.com/hashicorp/consul/acl"

func (t *DiscoveryTarget) GetEnterpriseMetadata() *acl.EnterpriseMeta {
	entMeta := &acl.EnterpriseMeta{Namespace: t.Namespace, Partition: t.Partition}
	entMeta.Normalize()
	return entMeta
}
