// +build consulent

package config

import "github.com/hashicorp/consul/agent/structs"

// EnterpriseMeta embeds fields we only use in consul-enterprise on service and check definitions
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
