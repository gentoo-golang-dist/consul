//go:build consulent

package types

import (
	"github.com/hashicorp/consul/internal/resource"
)

func RegisterEnterprise(r resource.Registry) {
	RegisterSamenessGroup(r)
}
