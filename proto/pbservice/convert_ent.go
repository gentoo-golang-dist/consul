//go:build consulent
// +build consulent

package pbservice

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommongogo"
)

func EnterpriseMetaToStructs(s pbcommongogo.EnterpriseMeta) structs.EnterpriseMeta {
	return structs.EnterpriseMeta{Partition: s.Partition, Namespace: s.Namespace}
}

func NewEnterpriseMetaFromStructs(t structs.EnterpriseMeta) pbcommongogo.EnterpriseMeta {
	return pbcommongogo.EnterpriseMeta{Partition: t.Partition, Namespace: t.Namespace}
}
