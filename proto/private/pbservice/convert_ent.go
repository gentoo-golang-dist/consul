//go:build consulent
// +build consulent

package pbservice

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/private/pbcommon"
)

func EnterpriseMetaToStructs(s *pbcommon.EnterpriseMeta) acl.EnterpriseMeta {
	if s == nil {
		return acl.EnterpriseMeta{}
	}
	return acl.EnterpriseMeta{Partition: s.Partition, Namespace: s.Namespace}
}

func NewEnterpriseMetaFromStructs(t acl.EnterpriseMeta) *pbcommon.EnterpriseMeta {
	return &pbcommon.EnterpriseMeta{Partition: t.Partition, Namespace: t.Namespace}
}
