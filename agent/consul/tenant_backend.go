// +build consulent

package consul

import (
	"google.golang.org/grpc"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/rpc/tenant"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbtenant"
)

type tenantBackend struct {
	srv   *Server
	apply *tenantApply
}

func (b *tenantBackend) FeatureCheck(features license.Features) error {
	return b.srv.FeatureCheck(features, false, true)
}

func (b *tenantBackend) ServersSupportTenants() bool {
	panic("implement me")
}

func (b *tenantBackend) ForwardToLeader(f func(*grpc.ClientConn) error) (handled bool, err error) {
	panic("implement me")
}

func (b *tenantBackend) ResolveToken(token string) (structs.ACLIdentity, acl.Authorizer, error) {
	return b.srv.ResolveTokenToIdentityAndAuthorizer(token)
}

func (b *tenantBackend) Store() tenant.Store {
	return b.srv.fsm.State()
}

func (b *tenantBackend) Apply() tenant.Apply {
	return b.apply
}

var _ tenant.Backend = (*tenantBackend)(nil)

type tenantApply struct {
	srv          *Server
	namespaceRPC *Namespace
}

func (a *tenantApply) Write(req *pbtenant.TenantWriteRequest) (*pbtenant.Tenant, error) {
	resp, err := a.srv.raftApplyProtobuf(structs.TenantWriteRequestType, req)
	if err != nil {
		return nil, err
	}
	// TODO: handle this in raftApply ?
	if err, ok := resp.(error); ok {
		return nil, err
	}
	return resp.(*pbtenant.Tenant), nil
}

func (a *tenantApply) Delete(req *pbtenant.TenantDeleteRequest) error {
	resp, err := a.srv.raftApplyProtobuf(structs.TenantDeleteRequestType, req)
	if err != nil {
		return err
	}
	// TODO: handle this in raftApply ?
	if err, ok := resp.(error); ok {
		return err
	}
	return nil
}

func (a *tenantApply) NamespaceWrite(req *pbnamespace.NamespaceWriteRequest) (*pbnamespace.Namespace, error) {
	var resp pbnamespace.Namespace
	err := a.namespaceRPC.Write(req, &resp)
	return &resp, err
}

var _ tenant.Apply = (*tenantApply)(nil)
