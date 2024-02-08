//go:build consulent

package expander_ent

import (
	"context"
	"sort"

	"github.com/hashicorp/consul/internal/controller"
	expanderTypes "github.com/hashicorp/consul/internal/multicluster/internal/controllers/exportedservices/expander/types"
	"github.com/hashicorp/consul/internal/multicluster/internal/types"
	"github.com/hashicorp/consul/internal/resource"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2"
	pbmulticlusterv2beta1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

type SamenessGroupExpander struct{}

func New() *SamenessGroupExpander {
	return &SamenessGroupExpander{}
}

func (sg *SamenessGroupExpander) List(ctx context.Context, rt controller.Runtime, req controller.Request) ([]*types.DecodedSamenessGroup, error) {
	return resource.ListDecodedResource[*pbmulticlusterv2beta1.SamenessGroup](ctx, rt.Client, &pbresource.ListRequest{
		Type: pbmulticlusterv2beta1.SamenessGroupType,
		Tenancy: &pbresource.Tenancy{
			Partition: req.ID.GetTenancy().GetPartition(),
		},
	})
}

func (sg *SamenessGroupExpander) Expand(
	consumers []*pbmulticluster.ExportedServicesConsumer,
	samenessGroupsNameToMemberMap map[string][]*pbmulticlusterv2beta1.SamenessGroupMember,
) (*expanderTypes.ExpandedConsumers, error) {
	expandedConsumers := &expanderTypes.ExpandedConsumers{
		Peers:      make([]string, 0),
		Partitions: make([]string, 0),
	}

	peersMap := make(map[string]struct{})
	partitionMap := make(map[string]struct{})
	for _, c := range consumers {
		switch c.ConsumerTenancy.(type) {
		case *pbmulticluster.ExportedServicesConsumer_Peer:
			peersMap[c.GetPeer()] = struct{}{}
		case *pbmulticluster.ExportedServicesConsumer_Partition:
			partitionMap[c.GetPartition()] = struct{}{}
		case *pbmulticluster.ExportedServicesConsumer_SamenessGroup:
			members, ok := samenessGroupsNameToMemberMap[c.GetSamenessGroup()]
			if !ok {
				expandedConsumers.MissingSamenessGroups = append(expandedConsumers.MissingSamenessGroups, c.GetSamenessGroup())
				continue
			}

			for _, member := range members {
				switch member.Member.(type) {
				case *pbmulticlusterv2beta1.SamenessGroupMember_Peer:
					peersMap[member.GetPeer()] = struct{}{}
				case *pbmulticlusterv2beta1.SamenessGroupMember_Partition:
					partitionMap[member.GetPartition()] = struct{}{}
				}
			}
		default:
			panic("unexpected consumer tenancy type")
		}
	}

	for peer := range peersMap {
		expandedConsumers.Peers = append(expandedConsumers.Peers, peer)
	}

	for parition := range partitionMap {
		expandedConsumers.Partitions = append(expandedConsumers.Partitions, parition)
	}

	sort.Strings(expandedConsumers.MissingSamenessGroups)
	sort.Strings(expandedConsumers.Partitions)
	sort.Strings(expandedConsumers.Peers)

	return expandedConsumers, nil
}
