// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package failover

import (
	"github.com/hashicorp/consul/internal/catalog/internal/controllers/failover/expander/expander_ent"
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/controller/dependency"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
)

func registerEnterpriseControllerWatchers(ctrl *controller.Controller) *controller.Controller {
	return ctrl.
		WithWatch(pbmulticluster.SamenessGroupType, dependency.WrapAndReplaceType(pbcatalog.ComputedFailoverPolicyType, dependency.CacheListMapper(pbcatalog.FailoverPolicyType, expander_ent.SgIndexName)))
}
