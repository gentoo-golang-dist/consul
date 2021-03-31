// +build consulent

package pbservice

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommon"
)

func EnterpriseMetaToStructs(s pbcommon.EnterpriseMeta) structs.EnterpriseMeta {
	return structs.EnterpriseMeta{Tenant: s.Tenant, Namespace: s.Namespace}
}

func NewEnterpriseMetaFromStructs(t structs.EnterpriseMeta) pbcommon.EnterpriseMeta {
	return pbcommon.EnterpriseMeta{Tenant: t.Tenant, Namespace: t.Namespace}
}
