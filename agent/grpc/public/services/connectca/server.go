package connectca

import (
	"google.golang.org/grpc"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto-public/pbconnectca"
)

type Server struct {
	store  StateStore
	logger hclog.Logger
}

type StateStore interface {
	EventPublisher() state.EventPublisher
	CAConfig(memdb.WatchSet) (uint64, *structs.CAConfiguration, error)
}

func NewServer(store StateStore, logger hclog.Logger) *Server {
	return &Server{
		store:  store,
		logger: logger,
	}
}

func (s *Server) Register(grpcServer *grpc.Server) {
	pbconnectca.RegisterConnectCAServiceServer(grpcServer, s)
}
