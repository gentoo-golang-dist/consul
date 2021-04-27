// +build consulent

package consul

import (
	"google.golang.org/grpc"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/rpc/partition"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

type partitionBackend struct {
	srv   *Server
	apply *partitionApply
}

func NewPartitionBackend(srv *Server) partition.Backend {
	return &partitionBackend{
		srv: srv,
		apply: &partitionApply{
			srv:          srv,
			namespaceRPC: &Namespace{srv: srv},
		},
	}
}

func (b *partitionBackend) FeatureCheck(features license.Features) error {
	return b.srv.FeatureCheck(features, false, true)
}

func (b *partitionBackend) ServersSupportPartitions() bool {
	panic("implement me")
}

func (b *partitionBackend) ForwardToLeader(f func(*grpc.ClientConn) error) (handled bool, err error) {
	// TODO: implement
	//panic("implement me")
	return false, nil
}

func (b *partitionBackend) ResolveToken(token string) (structs.ACLIdentity, acl.Authorizer, error) {
	return b.srv.ResolveTokenToIdentityAndAuthorizer(token)
}

func (b *partitionBackend) Store() partition.Store {
	return b.srv.fsm.State()
}

func (b *partitionBackend) Apply() partition.Apply {
	return b.apply
}

var _ partition.Backend = (*partitionBackend)(nil)

type partitionApply struct {
	srv          *Server
	namespaceRPC *Namespace
}

func (a *partitionApply) Write(req *pbpartition.PartitionWriteRequest) error {
	resp, err := a.srv.raftApplyProtobuf(structs.PartitionWriteRequestType, req)
	if err != nil {
		return err
	}
	// TODO: handle this in raftApply ?
	if err, ok := resp.(error); ok {
		return err
	}
	return nil
}

func (a *partitionApply) Delete(req *pbpartition.PartitionDeleteRequest) error {
	resp, err := a.srv.raftApplyProtobuf(structs.PartitionDeleteRequestType, req)
	if err != nil {
		return err
	}
	// TODO: handle this in raftApply ?
	if err, ok := resp.(error); ok {
		return err
	}
	return nil
}

func (a *partitionApply) NamespaceWrite(req *pbnamespace.NamespaceWriteRequest) (*pbnamespace.Namespace, error) {
	var resp pbnamespace.Namespace
	err := a.namespaceRPC.Write(req, &resp)
	return &resp, err
}

var _ partition.Apply = (*partitionApply)(nil)
