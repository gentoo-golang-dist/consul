//go:build consulent
// +build consulent

package pbcommon

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

var DefaultEnterpriseMeta = EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName}

func EnterpriseMetaToStructs(s *EnterpriseMeta) structs.EnterpriseMeta {
	if s == nil {
		return *structs.DefaultEnterpriseMetaInDefaultPartition()
	}
	return structs.EnterpriseMeta{Partition: s.Partition, Namespace: s.Namespace}
}

func NewEnterpriseMetaFromStructs(t structs.EnterpriseMeta) *EnterpriseMeta {
	return &EnterpriseMeta{Partition: t.Partition, Namespace: t.Namespace}
}
