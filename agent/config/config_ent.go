//go:build consulent
// +build consulent

package config

import "github.com/hashicorp/consul/agent/structs"

// EnterpriseMeta embeds fields we only use in consul-enterprise on service and check definitions
type EnterpriseMeta struct {
	Namespace *string `mapstructure:"namespace"`
	Partition *string `mapstructure:"partition"`
}

func (entMeta *EnterpriseMeta) ToStructs() structs.EnterpriseMeta {
	base := structs.EnterpriseMeta{}

	if entMeta != nil {
		if entMeta.Namespace != nil {
			base.Namespace = *(entMeta.Namespace)
		}
		if entMeta.Partition != nil {
			base.Partition = *(entMeta.Partition)
		}
	}

	return base
}
