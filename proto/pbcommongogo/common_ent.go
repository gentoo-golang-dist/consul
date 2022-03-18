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
