//go:build consulent
// +build consulent

package discoverychain

import "github.com/hashicorp/consul/agent/structs"

func (c *compiler) GetEnterpriseMeta() *structs.EnterpriseMeta {
	entMeta := structs.NewEnterpriseMetaWithPartition(c.evaluateInPartition, c.evaluateInNamespace)
	return &entMeta
}
