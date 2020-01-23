// +build consulent

package xds

import (
	envoycore "github.com/envoyproxy/go-control-plane/envoy/api/v2/core"
	"github.com/hashicorp/consul/agent/structs"
)

func parseEnterpriseMeta(node *envoycore.Node) *structs.EnterpriseMeta {
	// copy the default ent meta
	entMeta := *structs.DefaultEnterpriseMeta()

	val, ok := node.GetMetadata().GetFields()["namespace"]
	if !ok {
		return &entMeta
	}

	if namespace := val.GetStringValue(); namespace != "" {
		entMeta.Namespace = namespace
	}

	return &entMeta
}
