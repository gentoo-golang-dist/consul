// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package bridge

import (
	"context"

	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func (b *V2TenancyBridge) PartitionExists(partition string) (bool, error) {
	read, err := b.client.Read(context.Background(), &pbresource.ReadRequest{
		Id: &pbresource.ID{
			Name:    partition,
			Tenancy: resource.DefaultClusteredTenancy(),
			Type:    pbtenancy.PartitionType,
		},
	})
	return read != nil && read.Resource != nil, err
}

func (b *V2TenancyBridge) IsPartitionMarkedForDeletion(partition string) (bool, error) {
	read, err := b.client.Read(context.Background(), &pbresource.ReadRequest{
		Id: &pbresource.ID{
			Name:    partition,
			Tenancy: resource.DefaultClusteredTenancy(),
			Type:    pbtenancy.PartitionType,
		},
	})
	//TODO(dhiaayachi): add a check for DeletedAt when implemented.
	return read == nil || read.Resource == nil, err
}
