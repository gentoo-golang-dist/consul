// +build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/rpc/partition"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/serf/serf"
	"google.golang.org/grpc"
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
		Backend: NewPartitionBackend(s, deps.GRPCConnPool),
		Logger:  deps.Logger.Named("grpc-api.partition"),
	})
}
