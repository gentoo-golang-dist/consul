//go:build consulent
// +build consulent

package proxycfgglue

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func TestServerPeeredUpstreams_Enterprise(t *testing.T) {
	const (
		index    uint64 = 123
		nodeName        = "node-1"
	)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	store := state.NewStateStore(nil)
	enableVirtualIPs(t, store)

	registerService := func(t *testing.T, index uint64, peerName, partition, serviceName string) {
		require.NoError(t, store.EnsureRegistration(index, &structs.RegisterRequest{
			Node:           nodeName,
			Service:        &structs.NodeService{Service: serviceName, ID: serviceName},
			PeerName:       peerName,
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition, acl.DefaultNamespaceName),
		}))

		require.NoError(t, store.EnsureRegistration(index, &structs.RegisterRequest{
			Node: nodeName,
			Service: &structs.NodeService{
				Service: fmt.Sprintf("%s-proxy", serviceName),
				Kind:    structs.ServiceKindConnectProxy,
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: serviceName,
				},
			},
			PeerName:       peerName,
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(partition, acl.DefaultNamespaceName),
		}))
	}

	require.NoError(t, store.PartitionWrite(index, &pbpartition.Partition{Name: "partition-1"}))
	registerService(t, index, "peer-1", "partition-1", "web")

	require.NoError(t, store.PartitionWrite(index, &pbpartition.Partition{Name: "partition-2"}))
	registerService(t, index, "peer-2", "partition-2", "db")

	eventCh := make(chan proxycfg.UpdateEvent)
	dataSource := ServerPeeredUpstreams(ServerDataSourceDeps{
		GetStore:    func() Store { return store },
		ACLResolver: newStaticResolver(acl.ManageAll()),
	})
	require.NoError(t, dataSource.Notify(ctx, &structs.PartitionSpecificRequest{
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("partition-1", acl.DefaultNamespaceName),
	}, "", eventCh))

	result := getEventResult[*structs.IndexedPeeredServiceList](t, eventCh)
	require.Len(t, result.Services, 1)
}
