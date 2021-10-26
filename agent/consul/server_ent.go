// +build consulent

package consul

import (
	"fmt"

	"github.com/hashicorp/serf/serf"
	"google.golang.org/grpc"

	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/rpc/partition"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func init() {
	registerEndpoint(func(s *Server) interface{} { return &Namespace{s} })
}

func (s *Server) removeFailedNodeEnterprise(remove func(*serf.Serf, string) error, node, wanNode string) error {
	for _, segment := range s.segmentLAN {
		if err := remove(segment, node); err != nil {
			return err
		}
	}

	for _, id := range s.gossipNetwork.ListAreas() {
		area, ok := s.gossipNetwork.GetArea(id)
		if !ok {
			continue
		}

		if err := remove(area, wanNode); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) registerEnterpriseGRPCServices(deps Deps, srv *grpc.Server) {
	pbpartition.RegisterPartitionServiceServer(srv, &partition.Service{
		Backend: s.partitionBackend,
		Logger:  deps.Logger.Named("grpc-api.partition"),
	})
}

// lanPoolAllMembers is used to return the members all partitions and segments.
func (s *Server) lanPoolAllMembers() ([]serf.Member, error) {
	// First dump the members from the default segment/partition.
	members := s.LANMembersInAgentPartition()

	// Add in all of the segmented members.
	for _, segment := range s.segmentLAN {
		for _, member := range segment.Members() {
			// Only add servers from the default segment so they
			// don't show up multiple times.
			if ok, _ := metadata.IsConsulServer(member); ok {
				continue
			}
			members = append(members, member)
		}
	}

	// TODO(partitions): include partitions

	return members, nil
}

// LANMembers returns the LAN members for one of:
//
// - the requested partition
// - the requested segment
// - all segments
//
// This is limited to segments and partitions that the node is a member of.
func (s *Server) LANMembers(filter LANMemberFilter) ([]serf.Member, error) {
	if err := filter.Validate(); err != nil {
		return nil, err
	}

	if filter.Segment != "" {
		if segment, ok := s.segmentLAN[filter.Segment]; ok {
			return segment.Members(), nil
		}
		return nil, fmt.Errorf("segment %q not found", filter.Segment)
	}

	if filter.AllSegments {
		members := s.LANMembersInAgentPartition()

		for _, segment := range s.segmentLAN {
			for _, member := range segment.Members() {
				// Only add servers from the default segment so they
				// don't show up multiple times.
				if ok, _ := metadata.IsConsulServer(member); ok {
					continue
				}
				members = append(members, member)
			}
		}
		return members, nil
	}

	// TODO(partitions): actually use the partition field
	return s.serfLAN.Members(), nil
}
