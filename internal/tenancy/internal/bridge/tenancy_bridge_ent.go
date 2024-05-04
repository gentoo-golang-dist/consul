//go:build consulent

package bridge

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func (b *V2TenancyBridge) PartitionExists(partition string) (bool, error) {
	// The default partition always conceptually exists even if the resource
	// for it hasn't yet been created.
	if partition == resource.DefaultPartitionName {
		return true, nil
	}

	_, err := b.client.Read(context.Background(), &pbresource.ReadRequest{
		Id: &pbresource.ID{
			Name:    partition,
			Tenancy: resource.DefaultClusteredTenancy(),
			Type:    pbtenancy.PartitionType,
		},
	})
	switch {
	case err == nil:
		return true, nil
	case status.Code(err) == codes.NotFound:
		return false, nil
	default:
		return false, err
	}
}

func (b *V2TenancyBridge) IsPartitionMarkedForDeletion(partition string) (bool, error) {
	// The default partition always conceptually exists and can never be marked for
	// deletion even if the resource for it hasn't yet been created.
	if partition == resource.DefaultPartitionName {
		return false, nil
	}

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
