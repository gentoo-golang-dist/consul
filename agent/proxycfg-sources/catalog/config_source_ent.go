//go:build consulent
// +build consulent

package catalog

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

func GetEnterpriseMetaFromResourceID(id *pbresource.ID) *acl.EnterpriseMeta {
	return &acl.EnterpriseMeta{
		Partition: id.GetTenancy().GetPartition(),
		Namespace: id.GetTenancy().GetNamespace(),
	}
}
