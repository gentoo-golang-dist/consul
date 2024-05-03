//go:build consulent

package exportedservices

import (
	"github.com/hashicorp/consul/internal/controller"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
)

func registerEnterpriseResourcesWatchers(controller *controller.Controller) *controller.Controller {
	return controller.WithWatch(pbmulticluster.SamenessGroupType, ReplaceTypeForComputedExportedServices())
}
