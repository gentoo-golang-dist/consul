//go:build consulent
// +build consulent

package testauth

import "github.com/hashicorp/consul/acl"

type enterpriseConfig struct {
	// whether to map the namespace to a Consul namespace
	MapNamespace bool
}

func (v *Validator) testAuthEntMetaFromFields(fields map[string]string) *acl.EnterpriseMeta {
	if v.config.MapNamespace {
		return &acl.EnterpriseMeta{Namespace: fields[serviceAccountNamespaceField]}
	}
	return nil
}
