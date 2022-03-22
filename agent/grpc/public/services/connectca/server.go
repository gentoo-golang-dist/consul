package connectca

import (
	"google.golang.org/grpc"

	"github.com/hashicorp/consul/proto-public/pbconnectca"
)

type Server struct{}

func NewServer() *Server {
	return &Server{}
}

func (s *Server) Register(grpcServer *grpc.Server) {
	pbconnectca.RegisterConnectCAServiceServer(grpcServer, s)
}
