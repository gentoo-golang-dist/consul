//go:build consulent

package controllers

import (
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/tenancy/internal/controllers/namespace"
	"github.com/hashicorp/consul/internal/tenancy/internal/controllers/partition"
)

func Register(mgr *controller.Manager, deps Dependencies) {
	mgr.Register(partition.Controller(deps.Registry))
	mgr.Register(namespace.Controller(deps.Registry))
}
