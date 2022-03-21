//go:build consulent
// +build consulent

package pbcommongogo

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

var DefaultEnterpriseMeta = EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName}

func NewEnterpriseMetaFromStructs(t structs.EnterpriseMeta) *EnterpriseMeta {
	return &EnterpriseMeta{Partition: t.Partition, Namespace: t.Namespace}
}

func EnterpriseMetaToStructs(s *EnterpriseMeta, t *structs.EnterpriseMeta) {
	if s == nil {
		return
	}
	t.Partition = s.Partition
	t.Namespace = s.Namespace
}
func EnterpriseMetaFromStructs(t *structs.EnterpriseMeta, s *EnterpriseMeta) {
	if s == nil {
		return
	}
	s.Partition = t.Partition
	s.Namespace = t.Namespace
}
