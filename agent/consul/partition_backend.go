//go:build consulent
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

func (b *partitionBackend) ServersSupportPartitions() bool {
	// short circuit and return true if the partition already exists
	_, partition, err := b.srv.fsm.State().PartitionRead(nil, pbpartition.DefaultName)
	if err == nil && partition != nil {
		return true
	}

	return b.srv.DatacenterSupportsFeature(serversFeatureState{
		featureName: "partitions",
		featureFlag: gossipFeatureFlagAdminPartitions,
	}, &b.supported, false)
}

func (b *partitionBackend) InPrimaryDatacenter() bool {
	return b.srv.InPrimaryDatacenter()
}

func (b *partitionBackend) Forward(info structs.RPCInfo, f func(*grpc.ClientConn) error) (handled bool, err error) {
	return b.srv.ForwardGRPC(b.connPool, info, f)
}

func (b *partitionBackend) ResolveToken(token string) (structs.ACLIdentity, acl.Authorizer, error) {
	return b.srv.ACLResolver.ResolveTokenToIdentityAndAuthorizer(token)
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
