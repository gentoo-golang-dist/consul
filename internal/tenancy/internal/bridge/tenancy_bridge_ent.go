//go:build consulent

package bridge

import (
	"context"

	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func (b *V2TenancyBridge) PartitionExists(partition string) (bool, error) {
	rsp, err := b.client.Read(context.Background(), &pbresource.ReadRequest{
		Id: &pbresource.ID{
			Name:    partition,
			Tenancy: resource.DefaultClusteredTenancy(),
			Type:    pbtenancy.PartitionType,
		},
	})
	return rsp != nil && rsp.Resource != nil, err
}

func (b *V2TenancyBridge) IsPartitionMarkedForDeletion(partition string) (bool, error) {
	rsp, err := b.client.Read(context.Background(), &pbresource.ReadRequest{
		Id: &pbresource.ID{
			Name:    partition,
			Tenancy: resource.DefaultClusteredTenancy(),
			Type:    pbtenancy.PartitionType,
		},
	})
	if err != nil {
		return false, err
	}
	return resource.IsMarkedForDeletion(rsp.Resource), nil
}
