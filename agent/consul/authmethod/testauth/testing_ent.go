//go:build consulent
// +build consulent

package testauth

import "github.com/hashicorp/consul/agent/structs"

type enterpriseConfig struct {
	// whether to map the namespace to a Consul namespace
	MapNamespace bool
}

func (v *Validator) testAuthEntMetaFromFields(fields map[string]string) *structs.EnterpriseMeta {
	if v.config.MapNamespace {
		return &structs.EnterpriseMeta{Namespace: fields[serviceAccountNamespaceField]}
	}
	return nil
}
