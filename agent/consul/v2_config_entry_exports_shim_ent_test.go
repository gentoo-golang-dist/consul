//go:build consulent

package consul

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestEnterprise_V1ServiceExportsShim_Integration(t *testing.T) {
	t.Parallel()
	_, srv := testServerDC(t, "dc1")

	shim := NewExportedServicesShim(srv)
	testrpc.WaitForLeader(t, srv.RPC, "dc1")

	err := srv.fsm.State().PartitionWrite(0, &pbpartition.Partition{Name: "ap1"})
	require.NoError(t, err)

	v1ServiceExportsShimTests(t, shim, []*structs.ExportedServicesConfigEntry{
		{
			Name: "default",
			Services: []structs.ExportedService{
				{
					Name: "foo",
					Consumers: []structs.ServiceConsumer{
						{Peer: "cluster-01"},
					},
				},
			},
			RaftIndex: structs.RaftIndex{
				CreateIndex: 0,
				ModifyIndex: 1,
			},
		},
		{
			Name:           "ap1",
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", ""),
			Services: []structs.ExportedService{
				{
					Name: "bar",
					Consumers: []structs.ServiceConsumer{
						{Peer: "cluster-01"},
					},
				},
			},
			RaftIndex: structs.RaftIndex{
				CreateIndex: 0,
				ModifyIndex: 2,
			},
		},
	})
}
