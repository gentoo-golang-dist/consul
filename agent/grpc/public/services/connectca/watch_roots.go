package connectca

import (
	"github.com/gogo/protobuf/types"

	"github.com/hashicorp/consul/proto-public/pbconnectca"
)

func (s *Server) WatchRoots(_ *types.Empty, serverStream pbconnectca.ConnectCAService_WatchRootsServer) error {
	// TODO: DC forwarding.
	return nil
}
