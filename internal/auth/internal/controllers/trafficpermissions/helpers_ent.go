//go:build consulent

package trafficpermissions

import (
	"context"
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/controller/cache/index"
	"github.com/hashicorp/consul/internal/controller/cache/indexers"
	"github.com/hashicorp/consul/internal/resource"
	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

const SgIndexName = "samenessGroupIndex"

func registerEnterpriseControllerWatchers(ctrl *controller.Controller) *controller.Controller {
	return ctrl.
		WithWatch(pbmulticluster.SamenessGroupType, mapSamenessGroup)
}

func mapSamenessGroup(_ context.Context, rt controller.Runtime, res *pbresource.Resource) ([]controller.Request, error) {
	resources, err := rt.Cache.List(pbauth.TrafficPermissionsType, SgIndexName, res.GetId())
	if err != nil {
		return nil, err
	}

	var results []controller.Request
	for _, res := range resources {
		dec, err := resource.Decode[*pbauth.TrafficPermissions](res)

		if err != nil {
			return nil, err
		}

		if dec.Data == nil {
			continue
		}

		id := &pbresource.ID{
			Name:    dec.Data.Destination.IdentityName,
			Type:    pbauth.ComputedTrafficPermissionsType,
			Tenancy: res.Id.Tenancy,
		}

		results = append(results, controller.Request{ID: id})
	}

	return results, nil
}

func GetSamenessGroupIndex() *index.Index {
	return indexers.DecodedMultiIndexer(
		SgIndexName,
		index.ReferenceOrIDFromArgs,
		func(r *resource.DecodedResource[*pbauth.TrafficPermissions]) (bool, [][]byte, error) {
			mkIndex := func(sg string) []byte {
				return index.IndexFromRefOrID(&pbresource.Reference{
					Name: sg,
					Type: pbmulticluster.SamenessGroupType,
					Tenancy: &pbresource.Tenancy{
						Partition: r.Id.Tenancy.Partition,
					},
				})
			}
			indexes := make([][]byte, 0)
			for _, ap := range r.Data.Permissions {
				for _, source := range ap.Sources {
					if source.SamenessGroup != "" {
						indexes = append(indexes, mkIndex(source.SamenessGroup))
					}
				}
			}

			return true, indexes, nil
		},
	)
}
