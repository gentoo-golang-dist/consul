// +build consulent

package consul

import (
	"sync/atomic"

	"github.com/hashicorp/serf/serf"
	"google.golang.org/grpc"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/rpc/partition"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

type partitionBackend struct {
	srv          *Server
	apply        *partitionApply
	connPool     GRPCClientConner
	namespaceRPC *Namespace

	// supported tracks if all the servers in the datacenter have been shown to
	// support admin partitions.
	supported int32
}

func NewPartitionBackend(srv *Server, connPool GRPCClientConner) partition.Backend {
	return &partitionBackend{
		srv: srv,
		apply: &partitionApply{
			srv: srv,
		},
		namespaceRPC: &Namespace{srv: srv},
		connPool:     connPool,
	}
}

func (b *partitionBackend) FeatureCheck(features license.Features) error {
	return b.srv.licenseManager.FeatureCheck(features, false, true)
}

const gossipFeatureFlagAdminPartitions = "admpart"

func (b *partitionBackend) ServersSupportPartitions() bool {
	if atomic.LoadInt32(&b.supported) != 0 {
		return true
	}

	if b.srv.licenseManager.FeatureCheck(license.FeatureAdminPartitions, false, false) != nil {
		return false
	}

	state := serversPartitionsState{}
	b.srv.router.CheckServers(b.srv.config.Datacenter, state.update)

	// Only enable this once we are licensed
	if !state.noSupport && state.found {
		atomic.StoreInt32(&b.supported, 1)
		return true
	}

	return false
}

type serversPartitionsState struct {
	// noSupport indicates at least one processed server does not support partitions
	noSupport bool

	// found indicates that at least one server was processed
	found bool
}

func (s *serversPartitionsState) update(srv *metadata.Server) bool {
	if srv.Status != serf.StatusAlive && srv.Status != serf.StatusFailed {
		// they are left or something so regardless we treat these servers as meeting
		// the version requirement
		return true
	}

	s.found = true
	if enabled, ok := srv.FeatureFlags[gossipFeatureFlagAdminPartitions]; ok && enabled == 1 {
		return true
	}

	s.noSupport = true
	return false
}

func (b *partitionBackend) Forward(info structs.RPCInfo, f func(*grpc.ClientConn) error) (handled bool, err error) {
	return b.srv.ForwardGRPC(b.connPool, info, f)
}

func (b *partitionBackend) ResolveToken(token string) (structs.ACLIdentity, acl.Authorizer, error) {
	return b.srv.acls.ResolveTokenToIdentityAndAuthorizer(token)
}

func (b *partitionBackend) Store() partition.Store {
	return b.srv.fsm.State()
}

func (b *partitionBackend) Apply() partition.Apply {
	return b.apply
}

func (a *partitionBackend) NamespaceWrite(req *pbnamespace.NamespaceWriteRequest) (*pbnamespace.Namespace, error) {
	var resp pbnamespace.Namespace
	err := a.namespaceRPC.Write(req, &resp)
	return &resp, err
}

var _ partition.Backend = (*partitionBackend)(nil)

type partitionApply struct {
	srv *Server
}

func (a *partitionApply) Write(req *pbpartition.PartitionWriteRequest) error {
	_, err := a.srv.raftApplyProtobuf(structs.PartitionWriteRequestType, req)
	return err
}

func (a *partitionApply) Delete(req *pbpartition.PartitionDeleteRequest) error {
	_, err := a.srv.raftApplyProtobuf(structs.PartitionDeleteRequestType, req)
	return err
}

var _ partition.Apply = (*partitionApply)(nil)
