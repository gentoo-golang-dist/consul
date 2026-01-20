//go:build consulent

package cachetype

import (
	"testing"
	"time"

	"context"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/cache"
	"github.com/hashicorp/consul/agent/structs"
)

func TestExportingPartitions(t *testing.T) {
	rpc := TestRPC(t)
	typ := &ExportingPartitions{RPC: rpc}
	ctx := context.Background()
	// Expect the proper RPC call. This also sets the expected value
	// since that is return-by-pointer in the arguments.
	var resp *structs.IndexedPartitionNames
	rpc.On("RPC", mock.Anything, "Internal.ExportingPartitions", mock.Anything, mock.Anything).Return(nil).
		Run(func(args mock.Arguments) {
			req := args.Get(2).(*structs.ServiceSpecificRequest)
			require.Equal(t, uint64(24), req.MinQueryIndex)
			require.Equal(t, 1*time.Second, req.MaxQueryTime)
			require.True(t, req.AllowStale)
			require.Equal(t, "foo", req.ServiceName)

			reply := args.Get(3).(*structs.IndexedPartitionNames)
			reply.Partitions = []string{"ap1", "ap2", "ap3"}
			reply.Index = 48
			resp = reply
		})

	// Fetch
	resultA, err := typ.Fetch(
		ctx,
		cache.FetchOptions{
			MinIndex: 24,
			Timeout:  1 * time.Second,
		}, &structs.ServiceSpecificRequest{
			Datacenter:     "dc1",
			ServiceName:    "foo",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "bar"},
		})
	require.NoError(t, err)
	require.Equal(t, cache.FetchResult{
		Value: resp,
		Index: 48,
	}, resultA)

	rpc.AssertExpectations(t)
}
