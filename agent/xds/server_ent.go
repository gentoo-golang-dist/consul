//go:build consulent
// +build consulent

package xds

import (
	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func parseEnterpriseMeta(node *envoy_core_v3.Node) *acl.EnterpriseMeta {
	// copy the default ent meta
	entMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	ns := node.GetMetadata().GetFields()["namespace"]
	if namespace := ns.GetStringValue(); namespace != "" {
		entMeta.Namespace = namespace
	}

	ap := node.GetMetadata().GetFields()["partition"]
	if partition := ap.GetStringValue(); partition != "" {
		entMeta.Partition = partition
	}

	return &entMeta
}
