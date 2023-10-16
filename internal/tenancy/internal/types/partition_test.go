//go:build consulent

package types

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul/agent/grpc-external/services/resource"
	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	bridge "github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v1alpha1"
	"github.com/hashicorp/consul/proto/private/prototest"
)

func TestRead_Partition_Success(t *testing.T) {
	config := resource.Config{TenancyBridge: bridge.NewV2TenancyBridge()}
	client := svctest.RunResourceServiceWithConfig(t, config, Register)
	client = rtest.NewClient(client)

	res := rtest.Resource(PartitionType, "ap1").
		WithData(t, validPartition()).
		Write(t, client)

	readRsp, err := client.Read(context.Background(), &pbresource.ReadRequest{Id: res.Id})
	require.NoError(t, err)
	prototest.AssertDeepEqual(t, res, readRsp.Resource)
}

func TestRead_Partition_NotFound(t *testing.T) {
	config := resource.Config{TenancyBridge: bridge.NewV2TenancyBridge()}
	client := svctest.RunResourceServiceWithConfig(t, config, Register)

	client = rtest.NewClient(client)
	res := rtest.Resource(PartitionType, "ap1").WithData(t, validPartition()).Build()

	_, err := client.Read(context.Background(), &pbresource.ReadRequest{Id: res.Id})
	require.Error(t, err)
	require.Equal(t, codes.NotFound.String(), status.Code(err).String())
}

func validPartition() *pbtenancy.Partition {
	return &pbtenancy.Partition{
		Description: "admin partition",
	}
}
