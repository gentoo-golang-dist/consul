// +build consulent

package config

import "github.com/hashicorp/consul/agent/structs"

// fixme(kit): stub to fix the enterprise build before we merge in auditing
type EnterpriseConfig struct{}

// EnterpriseMeta - right now its just a struct wrapper for the Namespace
type EnterpriseMeta struct {
	Namespace *string `json:"namespace,omitempty" hcl:"namespace" mapstructure:"namespace"`
}

func (entMeta *EnterpriseMeta) ToStructs() structs.EnterpriseMeta {
	base := structs.EnterpriseMeta{}

	if entMeta != nil && entMeta.Namespace != nil {
		base.Namespace = *(entMeta.Namespace)
	}

	return base
}
