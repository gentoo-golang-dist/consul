//go:build consulent

package state

import (
	"sort"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/configentry"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbconfigentry"
	"github.com/hashicorp/go-memdb"
)

func getSimplifiedExportedServices(
	tx ReadTxn,
	ws memdb.WatchSet,
	overrides map[configentry.KindName]structs.ConfigEntry,
	entMeta acl.EnterpriseMeta,
) (uint64, *SimplifiedExportedServices, error) {
	// Get the exports config
	maxIdx, exportConf, err := getExportedServicesConfigEntryTxn(tx, ws, overrides, &entMeta)
	if err != nil {
		return 0, nil, err
	}
	if exportConf == nil {
		return maxIdx, nil, nil
	}
	// Clone because we will be mutating it and don't want to affect the state-store version.
	simpleConf := SimplifiedExportedServices(*exportConf.DeepCopy())

	// Fetch and store all referenced sameness groups.
	samenessGroups := make(map[string]*structs.SamenessGroupConfigEntry)
	for s := range simpleConf.Services {
		for _, c := range simpleConf.Services[s].Consumers {
			_, found := samenessGroups[c.SamenessGroup]
			if found || c.SamenessGroup == "" {
				continue
			}
			idx, sg, err := getSamenessGroupConfigEntryTxn(tx, ws, c.SamenessGroup, nil, entMeta.PartitionOrDefault())
			if err != nil {
				return 0, nil, err
			}
			if idx > maxIdx {
				maxIdx = idx
			}
			if sg != nil {
				samenessGroups[c.SamenessGroup] = sg
			}
		}
	}

	// Expand and multiply the output records of the consumers by removing sameness-groups.
	output := make([]structs.ExportedService, 0, len(simpleConf.Services))
	for _, svc := range simpleConf.Services {
		// Store consumers in a map for duplicate removal. We also want to maintain original
		// ordering of the entries, so we store the actual output in a slice.
		dups := make(map[structs.ServiceConsumer]struct{})
		cons := make([]structs.ServiceConsumer, 0, len(svc.Consumers))
		for _, c := range svc.Consumers {
			// Copy the record without modifying if it isn't using a sameness group.
			if c.SamenessGroup == "" {
				if _, ok := dups[c]; !ok {
					dups[c] = struct{}{}
					cons = append(cons, c)
				}
				continue
			}
			sg := samenessGroups[c.SamenessGroup]
			// Ignore if not found
			if sg == nil {
				continue
			}
			for _, m := range sg.AllMembers() {
				out := structs.ServiceConsumer{
					Partition: m.Partition,
					Peer:      m.Peer,
				}
				if _, ok := dups[out]; !ok {
					dups[out] = struct{}{}
					cons = append(cons, out)
				}
			}
		}
		svc.Consumers = cons
		output = append(output, svc)
	}

	simpleConf.Services = output
	// Create a fake raft index, since we have performed a data join from multiple sources.
	simpleConf.RaftIndex = structs.RaftIndex{
		CreateIndex: maxIdx,
		ModifyIndex: maxIdx,
	}
	return maxIdx, &simpleConf, nil
}

func (s *Store) GetSimplifiedExportedServices(ws memdb.WatchSet, entMeta acl.EnterpriseMeta) (uint64, *SimplifiedExportedServices, error) {
	tx := s.db.Txn(false)
	defer tx.Abort()
	return getSimplifiedExportedServices(tx, ws, nil, entMeta)
}

func prepareExportedServicesResponse(exportedServices []structs.ExportedService, entMeta *acl.EnterpriseMeta) []*pbconfigentry.ResolvedExportedService {
	resp := make([]*pbconfigentry.ResolvedExportedService, len(exportedServices))

	for idx, exportedService := range exportedServices {
		consumerPeers := []string{}
		consumerPartitions := []string{}

		for _, consumer := range exportedService.Consumers {
			if consumer.Peer != "" {
				consumerPeers = append(consumerPeers, consumer.Peer)
			}

			if consumer.Partition != "" {
				consumerPartitions = append(consumerPartitions, consumer.Partition)
			}
		}

		sort.Strings(consumerPeers)
		sort.Strings(consumerPartitions)

		svcEntMeta := acl.NewEnterpriseMetaWithPartition(entMeta.PartitionOrDefault(), exportedService.Namespace)

		resp[idx] = &pbconfigentry.ResolvedExportedService{
			Service:        exportedService.Name,
			EnterpriseMeta: pbcommon.NewEnterpriseMetaFromStructs(svcEntMeta),
			Consumers: &pbconfigentry.Consumers{
				Peers:      consumerPeers,
				Partitions: consumerPartitions,
			},
		}
	}

	return resp
}
