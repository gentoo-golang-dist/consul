//go:build consulent

package types

import (
	"github.com/hashicorp/consul/internal/resource"
)

const (
	GroupName      = "multicluster"
	VersionV2Beta1 = "v2beta1"
	CurrentVersion = VersionV2Beta1
)

func RegisterEnterprise(r resource.Registry) {
	RegisterSamenessGroup(r)
}
