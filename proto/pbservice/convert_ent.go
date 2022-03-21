//go:build consulent
// +build consulent

package pbservice

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommon"
)

func EnterpriseMetaToStructs(s *pbcommon.EnterpriseMeta) structs.EnterpriseMeta {
	if s == nil {
		return structs.EnterpriseMeta{}
	}
	return structs.EnterpriseMeta{Partition: s.Partition, Namespace: s.Namespace}
}

func NewEnterpriseMetaFromStructs(t structs.EnterpriseMeta) *pbcommon.EnterpriseMeta {
	return &pbcommon.EnterpriseMeta{Partition: t.Partition, Namespace: t.Namespace}
}
