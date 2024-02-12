//go:build consulent

package tenancytest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/proto/private/prototest"
)

func TestRead_Partition_Success(t *testing.T) {
	client := rtest.NewClient(svctest.NewResourceServiceBuilder().WithV2Tenancy(true).Run(t))

	res := rtest.Resource(pbtenancy.PartitionType, "ap1").
		WithData(t, validPartition()).
		Write(t, client)

	readRsp, err := client.Read(context.Background(), &pbresource.ReadRequest{Id: res.Id})
	require.NoError(t, err)
	prototest.AssertDeepEqual(t, res, readRsp.Resource)
}

func TestRead_Partition_NotFound(t *testing.T) {
	client := rtest.NewClient(svctest.NewResourceServiceBuilder().WithV2Tenancy(true).Run(t))

	res := rtest.Resource(pbtenancy.PartitionType, "ap1").WithData(t, validPartition()).Build()

	_, err := client.Read(context.Background(), &pbresource.ReadRequest{Id: res.Id})
	require.Error(t, err)
	require.Equal(t, codes.NotFound.String(), status.Code(err).String())
}

func validPartition() *pbtenancy.Partition {
	return &pbtenancy.Partition{
		Description: "admin partition",
	}
}
