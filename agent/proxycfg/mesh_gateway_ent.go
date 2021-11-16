//go:build consulent
// +build consulent

package proxycfg

import (
	"context"
	"fmt"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/agent/cache"
	cachetype "github.com/hashicorp/consul/agent/cache-types"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/logging"
)

const exportingPartitionsWatchID = "exporting-partitions"

func (s *handlerMeshGateway) initializeEntWatches(ctx context.Context) error {
	err := s.cache.Notify(ctx, cachetype.ExportingPartitionsName, &structs.ServiceSpecificRequest{
		Datacenter:     s.source.Datacenter,
		QueryOptions:   structs.QueryOptions{Token: s.token},
		ServiceName:    s.service,
		EnterpriseMeta: s.proxyID.EnterpriseMeta,
	}, exportingPartitionsWatchID, s.ch)
	if err != nil {
		s.logger.Named(logging.MeshGateway).
			Error("failed to register watch for exporting partitions", "error", err)
		return err
	}
	return nil
}

func (s *handlerMeshGateway) handleEntUpdate(logger hclog.Logger, ctx context.Context, u cache.UpdateEvent, snap *ConfigSnapshot) error {
	switch u.CorrelationID {
	case exportingPartitionsWatchID:
		resp, ok := u.Result.(*structs.IndexedPartitionNames)
		if !ok {
			return fmt.Errorf("invalid type for response: %T", u.Result)
		}
		for _, partition := range resp.Partitions {
			if partition == s.proxyID.Partition {
				continue
			}

			gk := GatewayKey{Datacenter: s.source.Datacenter, Partition: partition}

			if _, ok := snap.MeshGateway.WatchedGateways[gk.String()]; !ok {
				ctx, cancel := context.WithCancel(ctx)
				err := s.cache.Notify(ctx, cachetype.InternalServiceDumpName, &structs.ServiceDumpRequest{
					Datacenter:     s.source.Datacenter,
					QueryOptions:   structs.QueryOptions{Token: s.token},
					ServiceKind:    structs.ServiceKindMeshGateway,
					UseServiceKind: true,
					Source:         *s.source,
					EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(partition),
				}, fmt.Sprintf("mesh-gateway:%s", gk.String()), s.ch)

				if err != nil {
					logger.Error("failed to register watch for mesh-gateway",
						"datacenter", s.source.Datacenter,
						"partition", partition,
						"error", err,
					)
					cancel()
					return err
				}
				snap.MeshGateway.WatchedGateways[gk.String()] = cancel
			}
		}

		for key, cancelFn := range snap.MeshGateway.WatchedGateways {
			gk := gatewayKeyFromString(key)
			if gk.Datacenter != s.source.Datacenter {
				// Cross-DC watches are handled by the datacenters watch.
				continue
			}

			found := false
			for _, part := range resp.Partitions {
				if gk.Partition == part {
					found = true
					break
				}
			}
			if !found {
				delete(snap.MeshGateway.WatchedGateways, key)
				cancelFn()
			}
		}

	default:
		// do nothing for now

	}
	return nil
}
