//go:build consulent

package resource_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func TestDelete_BlockDeleteDefaultPartition(t *testing.T) {
	client := svctest.NewResourceServiceBuilder().WithV2Tenancy(true).Run(t)

	id := &pbresource.ID{
		Name:    resource.DefaultPartitionName,
		Type:    pbtenancy.PartitionType,
		Tenancy: &pbresource.Tenancy{},
	}
	_, err := client.Delete(context.Background(), &pbresource.DeleteRequest{Id: id})
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument.String(), status.Code(err).String())
	require.ErrorContains(t, err, "cannot delete default partition")
}
