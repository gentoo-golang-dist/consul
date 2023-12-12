//go:build consulent

package types

import (
	"github.com/hashicorp/consul/internal/resource"
)

func RegisterEnterpriseTypes(r resource.Registry) {
	RegisterSamenessGroup(r)
}
