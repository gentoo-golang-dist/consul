//go:build consulent

package tenancy

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func createPartition(t *testing.T, resourceServiceClient *Client, apName string) *pbresource.Resource {
	partition := &pbresource.Resource{
		Id: &pbresource.ID{
			Name:    apName,
			Type:    pbtenancy.PartitionType,
			Tenancy: &pbresource.Tenancy{},
		},
	}
	rsp, err := resourceServiceClient.Write(context.Background(), &pbresource.WriteRequest{Resource: partition})
	require.NoError(t, err)
	partition = resourceServiceClient.WaitForResourceExists(t, rsp.Resource.Id)

	return partition
}
