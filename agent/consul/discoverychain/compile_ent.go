//go:build consulent
// +build consulent

package discoverychain

import "github.com/hashicorp/consul/acl"

func (c *compiler) GetEnterpriseMeta() *acl.EnterpriseMeta {
	entMeta := acl.NewEnterpriseMetaWithPartition(c.evaluateInPartition, c.evaluateInNamespace)
	return &entMeta
}
