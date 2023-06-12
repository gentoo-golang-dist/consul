//go:build consulent
// +build consulent

package proxycfgglue

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/submatview"
	"github.com/hashicorp/consul/proto/private/pbsubscribe"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestServiceServiceList_Enterprise(t *testing.T) {
	const (
		index      uint64 = 123
		datacenter        = "dc1"
	)

	events := []stream.Event{
		{
			Index: index,
			Topic: pbsubscribe.Topic_ServiceList,
			Payload: &state.EventPayloadServiceListUpdate{
				Op:   pbsubscribe.CatalogOp_Register,
				Name: "service",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "partition-a",
					Namespace: "namespace-a",
				},
			},
		},
		{
			Index: index,
			Topic: pbsubscribe.Topic_ServiceList,
			Payload: &state.EventPayloadServiceListUpdate{
				Op:   pbsubscribe.CatalogOp_Register,
				Name: "service",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "partition-a",
					Namespace: "namespace-b",
				},
			},
		},
		{
			Index: index,
			Topic: pbsubscribe.Topic_ServiceList,
			Payload: &state.EventPayloadServiceListUpdate{
				Op:   pbsubscribe.CatalogOp_Register,
				Name: "service",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "partition-b",
					Namespace: "namespace-a",
				},
			},
		},
	}

	testCases := map[string]struct {
		entMeta     acl.EnterpriseMeta
		numServices int
	}{
		"wildcard": {
			entMeta:     *structs.WildcardEnterpriseMetaInPartition(structs.WildcardSpecifier),
			numServices: 3,
		},
		"partition filter": {
			entMeta:     *structs.WildcardEnterpriseMetaInPartition("partition-a"),
			numServices: 2,
		},
		"namespace filter": {
			entMeta: acl.EnterpriseMeta{
				Partition: structs.WildcardSpecifier,
				Namespace: "namespace-a",
			},
			numServices: 2,
		},
		"partition + namespace filter": {
			entMeta: acl.EnterpriseMeta{
				Partition: "partition-a",
				Namespace: "namespace-a",
			},
			numServices: 1,
		},
	}
	for desc, tc := range testCases {
		t.Run(desc, func(t *testing.T) {
			logger := testutil.Logger(t)

			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)

			store := submatview.NewStore(logger)
			go store.Run(ctx)

			publisher := stream.NewEventPublisher(10 * time.Second)
			publisher.RegisterHandler(
				pbsubscribe.Topic_ServiceList,
				func(_ stream.SubscribeRequest, buf stream.SnapshotAppender) (uint64, error) {
					buf.Append(events)
					return index, nil
				},
				true,
			)
			go publisher.Run(ctx)

			dataSource := ServerServiceList(ServerDataSourceDeps{
				Datacenter:     datacenter,
				ACLResolver:    newStaticResolver(acl.ManageAll()),
				ViewStore:      store,
				EventPublisher: publisher,
				Logger:         logger,
			}, nil)

			eventCh := make(chan proxycfg.UpdateEvent)
			require.NoError(t, dataSource.Notify(ctx, &structs.DCSpecificRequest{
				Datacenter:     datacenter,
				EnterpriseMeta: tc.entMeta,
			}, "", eventCh))

			result := getEventResult[*structs.IndexedServiceList](t, eventCh)
			require.Len(t, result.Services, tc.numServices)
		})
	}
}
