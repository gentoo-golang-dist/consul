//go:build consulent
// +build consulent

package types

import (
	"github.com/hashicorp/consul/internal/resource"
)

func Register(r resource.Registry) {
	RegisterPartition(r)
	RegisterNamespace(r)
}
