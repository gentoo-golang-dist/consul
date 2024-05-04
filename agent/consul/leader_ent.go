// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package consul

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/oklog/ulid/v2"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/storage"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func (s *Server) createDefaultPartition(ctx context.Context, b storage.Backend) error {
	readID := &pbresource.ID{
		Type:    pbtenancy.PartitionType,
		Name:    resource.DefaultPartitionName,
		Tenancy: resource.DefaultClusteredTenancy(),
	}

	read, err := b.Read(ctx, storage.StrongConsistency, readID)

	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("failed to read the %q partition: %v", resource.DefaultPartitionName, err)
	}
	if read == nil && errors.Is(err, storage.ErrNotFound) {
		apData, err := anypb.New(&pbtenancy.Partition{Description: "default partition"})
		if err != nil {
			return err
		}

		// create a default partition
		apID := &pbresource.ID{
			Type:    pbtenancy.PartitionType,
			Name:    resource.DefaultPartitionName,
			Tenancy: resource.DefaultClusteredTenancy(),
			Uid:     ulid.Make().String(),
		}

		_, err = b.WriteCAS(ctx, &pbresource.Resource{
			Id:         apID,
			Generation: ulid.Make().String(),
			Data:       apData,
			Metadata: map[string]string{
				"generated_at": time.Now().Format(time.RFC3339),
			},
		})

		if err != nil {
			return fmt.Errorf("failed to create the %q partition: %v", resource.DefaultPartitionName, err)
		}
	}
	s.logger.Info("Created", "partition", resource.DefaultPartitionName)

	return nil
}
