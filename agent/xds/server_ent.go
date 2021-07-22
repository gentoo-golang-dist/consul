// +build consulent

package xds

import (
	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"

	"github.com/hashicorp/consul/agent/structs"
)

func parseEnterpriseMeta(node *envoy_core_v3.Node) *structs.EnterpriseMeta {
	// copy the default ent meta
	entMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	val, ok := node.GetMetadata().GetFields()["namespace"]
	if !ok {
		return &entMeta
	}

	if namespace := val.GetStringValue(); namespace != "" {
		entMeta.Namespace = namespace
	}

	return &entMeta
}
