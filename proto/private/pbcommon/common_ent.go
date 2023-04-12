//go:build consulent
// +build consulent

package pbcommon

import (
	"github.com/hashicorp/consul/acl"
)

var DefaultEnterpriseMeta = &EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName}

func NewEnterpriseMetaFromStructs(t acl.EnterpriseMeta) *EnterpriseMeta {
	return &EnterpriseMeta{Partition: t.Partition, Namespace: t.Namespace}
}

func EnterpriseMetaToStructs(s *EnterpriseMeta, t *acl.EnterpriseMeta) {
	if s == nil {
		return
	}
	t.Partition = s.Partition
	t.Namespace = s.Namespace
}
func EnterpriseMetaFromStructs(t *acl.EnterpriseMeta, s *EnterpriseMeta) {
	if s == nil {
		return
	}
	s.Partition = t.Partition
	s.Namespace = t.Namespace
}
