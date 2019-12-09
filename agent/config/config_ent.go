// +build consulent

package config

import "github.com/hashicorp/consul/agent/structs"

// EnterpriseMeta - right now its just a struct wrapper for the Namespace
type EnterpriseMeta struct {
	Namespace *string `json:"namespace,omitempty" hcl:"namespace" mapstructure:"namespace"`
}

func (entMeta *EnterpriseMeta) ToStructs() structs.EnterpriseMeta {
	base := *structs.DefaultEnterpriseMeta()

	if entMeta != nil && entMeta.Namespace != nil {
		base.Namespace = *(entMeta.Namespace)
	}

	return base
}
