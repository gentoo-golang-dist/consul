// +build consulent

package tenant

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/armon/go-metrics"
	"github.com/gogo/protobuf/types"
	"github.com/hashicorp/go-hclog"
	"google.golang.org/grpc"

	"github.com/hashicorp/consul/proto/pbcommon"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbtenant"
)

// Server implements pbtenant.TenantService to provide RPC operations for managing
// tenants.
type Server struct {
	Backend Backend
	Logger  hclog.Logger
}

var _ pbtenant.TenantServiceServer = (*Server)(nil)

type Backend interface {
	// FeatureCheck if the features are allowed by the license. Returns an error
	// if the feature is not allowed.
	// FeatureCheck will also log a warning, so in some cases the error can be
	// ignored if the desire is to simply log a warning.
	FeatureCheck(features license.Features) error

	// ServersSupportTenants returns true if all servers have been upgraded and
	// can accept writes for Tenants.
	ServersSupportTenants() bool

	// ForwardToLeader checks if the current server is not the leader and forwards
	// the request to the leader if it is not.
	ForwardToLeader(f func(*grpc.ClientConn) error) (handled bool, err error)

	// TODO: a single interface for all these ResolveToken functions, share with subscribe.go
	ResolveToken(secretID string) (structs.ACLIdentity, acl.Authorizer, error)

	Store() Store
	Apply() Apply
}

// Store provides a read-only interface for querying Tenant data.
//
// TODO: probably remove the WatchSet arguments in state.Store, since we don't
// need those anymore. I think they may have only been used for blocking queries.
// TODO: maybe also remove the max index return value?
type Store interface {
	TenantRead(name string) (*pbtenant.Tenant, error)
	TenantList() ([]*pbtenant.Tenant, error)
}

// Apply provides a write-only interface for persisting Tenant data.
//
// TODO: handle casting the response to error in the interface implementation
//	if respErr, ok := respRaw.(error); ok {
//		return respErr
//	}
type Apply interface {
	Write(req *pbtenant.TenantWriteRequest) (*pbtenant.Tenant, error)
	Delete(req *pbtenant.TenantDeleteRequest) error
	NamespaceWrite(req *pbnamespace.NamespaceRaftWriteRequest) (*pbnamespace.Namespace, error)
}

func (s *Server) Read(
	ctx context.Context,
	req *pbtenant.TenantReadRequest,
) (*pbtenant.TenantResponse, error) {
	// Only warn for expiration of a read request
	// TODO(tenants): update to the correct feature name
	_ = s.Backend.FeatureCheck(license.FeatureNamespaces)

	if req.RequireConsistent {
		var resp *pbtenant.TenantResponse
		handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
			var err error
			resp, err = pbtenant.NewTenantServiceClient(conn).Read(ctx, req)
			return err
		})
		if handled || err != nil {
			return resp, err
		}
	}

	defer metrics.MeasureSince([]string{"tenant", "read"}, time.Now())

	// all tenant names are case-insensitive so coerce to lower case
	tenantName := strings.ToLower(req.Name)

	identity, authz, err := s.Backend.ResolveToken(req.Token)
	if err != nil {
		return nil, err
	}
	if identity != nil && identity.EnterpriseMetadata().TenantOrDefault() == tenantName && identity.ID() != structs.ACLTokenAnonymousID {
		// allow access for a token to read its own tenant - except for the anonymous token.
		// todo(tenants): does this matter for tenants?
	} else if authz != nil && authz.OperatorRead(nil) != acl.Allow {
		return nil, acl.ErrPermissionDenied
	}

	tenant, err := s.Backend.Store().TenantRead(tenantName)
	if err != nil {
		return nil, err
	}
	return &pbtenant.TenantResponse{Tenant: tenant}, nil
}

var errFeatureNotAvailable = fmt.Errorf("tenants are not available until all servers in the datacenter supports the feature")

func (s *Server) Write(
	ctx context.Context,
	req *pbtenant.TenantWriteRequest,
) (*pbtenant.Tenant, error) {
	// TODO(tenants): update to the correct feature name
	if err := s.Backend.FeatureCheck(license.FeatureNamespaces); err != nil {
		return nil, err
	}

	if !s.Backend.ServersSupportTenants() {
		return nil, errFeatureNotAvailable
	}

	var resp *pbtenant.Tenant
	handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
		var err error
		resp, err = pbtenant.NewTenantServiceClient(conn).Write(ctx, req)
		return err
	})
	if handled || err != nil {
		return resp, err
	}

	defer metrics.MeasureSince([]string{"tenant", "write"}, time.Now())

	// ensure all Tenant names are lower case
	req.Tenant.Name = strings.ToLower(req.Tenant.Name)

	_, authz, err := s.Backend.ResolveToken(req.Token)
	switch {
	case err != nil:
		return nil, err
	case authz != nil && authz.OperatorWrite(nil) != acl.Allow:
		return nil, acl.ErrPermissionDenied
	}

	// TODO: expose this from some common package that is not agent/consul
	//if err := validateTenancyEntityWrite("Tenant", req.Tenant.Name); err != nil {
	//	return err
	//}

	existing, err := s.Backend.Store().TenantRead(req.Tenant.Name)
	if err != nil {
		return nil, err
	}

	// todo(tenants): handle deferred deletes for tenants

	// TODO: separate types for Raft operations?
	req.WriteRequest = pbcommon.WriteRequest{} // remove request data
	_, err = s.Backend.Apply().Write(req)
	if err != nil {
		return nil, fmt.Errorf("Failed to apply Tenant write request: %v", err)
	}

	// TODO(dnephin): could we call the namespace.Write RPC endpoint instead of
	// calling raft apply? That would remove the need to initialize ACLs and
	// removing ACLs from the cache (everything below here).

	// If we're creating a new Tenant, create the default namespace for that tenant along with the management
	// policy for that default namespace.
	if existing == nil && req.Tenant.Name != pbtenant.DefaultName {
		raftNamespaceReq := pbnamespace.NamespaceRaftWriteRequest{
			Namespaces: []*pbnamespace.Namespace{{
				Name:   pbnamespace.DefaultName,
				Tenant: req.Tenant.Name,
			}},
			AllowMissingACLIDs: false,
		}

		_, err := s.Backend.Apply().NamespaceWrite(&raftNamespaceReq)
		if err != nil {
			return nil, err
		}

		// todo(tenants): pull out this code to reuse with Namespace.Write
		//policyID, err := lib.GenerateUUID(s.Backend.checkPolicyUUID)
		//if err != nil {
		//	return fmt.Errorf("Failed to generate tenant-management policy id: %v", err)
		//}
		//raftACLPolicyReq := structs.ACLPolicyBatchSetRequest{
		//	Policies: structs.ACLPolicies{
		//		&structs.ACLPolicy{
		//			ID:          policyID,
		//			Name:        "namespace-management",
		//			Description: "Default policy that grants all available privileges within a single namespace",
		//			Rules:       structs.ACLPolicyNamespaceManagement,
		//			Syntax:      acl.SyntaxCurrent,
		//			EnterpriseMeta: structs.EnterpriseMeta{
		//				Tenant:    req.Tenant.Name,
		//				Namespace: pbnamespace.DefaultName,
		//			},
		//		},
		//	},
		//}
		//
		//raftACLPolicyReq.Policies[0].SetHash(true)
		//
		//raw, err := s.Backend.raftApplyMsgpack(structs.ACLPolicySetRequestType, &raftACLPolicyReq)
		//if err != nil {
		//	return fmt.Errorf("failed to create namespace-management policy: %v", err)
		//}
		//
		//if respErr, ok := raw.(error); ok {
		//	// suppress errors regarding namespace-management ACL policy injection. If two requests to create
		//	// a namespace are issued at the same time its possible that the second request will attempt
		//	// to inject the policy but fail due to name collisions (the UUIDs will be different). In that case
		//	// we don't want to error in the RPC. I probably should have originally made this a single transaction
		//	// but now that namespaces have been released making it be that way would be backwards incompatible.
		//	// For now this is the best we can do.
		//	if !strings.Contains(respErr.Error(), "A policy with name \"namespace-management\" already exists") {
		//		return fmt.Errorf("failed to create namespace-management policy: %v", respErr)
		//	}
		//}
	}
	//
	//s.Backend.acls.cache.RemoveIdentity(namespaceIdentityID(req.Tenant.Name))

	tenant, err := s.Backend.Store().TenantRead(req.Tenant.Name)
	if err != nil {
		return nil, fmt.Errorf("failed tenant lookup after applying the write request: %v", err)
	}
	return tenant, nil
}

func (s *Server) Delete(
	ctx context.Context,
	req *pbtenant.TenantDeleteRequest,
) (*types.Empty, error) {
	// TODO(tenants): update to the correct feature name
	if err := s.Backend.FeatureCheck(license.FeatureNamespaces); err != nil {
		return nil, err
	}

	if !s.Backend.ServersSupportTenants() {
		return nil, errFeatureNotAvailable
	}

	handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
		_, err := pbtenant.NewTenantServiceClient(conn).Delete(ctx, req)
		return err
	})
	if handled || err != nil {
		return nil, err
	}

	defer metrics.MeasureSince([]string{"tenant", "delete"}, time.Now())

	_, authz, err := s.Backend.ResolveToken(req.Token)
	switch {
	case err != nil:
		return nil, err
	case authz != nil && authz.OperatorWrite(nil) != acl.Allow:
		return nil, acl.ErrPermissionDenied
	}

	// TODO:
	//tenantName := strings.ToLower(req.Name)
	//if err := validateTenancyEntityDelete("Tenant", tenantName); err != nil {
	//	return err
	//}

	// todo(tenants): handle deferred deletes for tenants

	// TODO: separate types for Raft operations?
	req.WriteRequest = pbcommon.WriteRequest{} // remove request data
	err = s.Backend.Apply().Delete(req)
	return nil, err
}

func (s *Server) List(
	ctx context.Context,
	req *pbtenant.TenantListRequest,
) (*pbtenant.TenantListResponse, error) {
	// Only warn for expiration of a read request
	// TODO(tenants): update to the correct feature name
	_ = s.Backend.FeatureCheck(license.FeatureNamespaces)

	if req.RequireConsistent {
		var resp *pbtenant.TenantListResponse
		handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
			var err error
			resp, err = pbtenant.NewTenantServiceClient(conn).List(ctx, req)
			return err
		})
		if handled || err != nil {
			return resp, err
		}
	}

	defer metrics.MeasureSince([]string{"tenant", "list"}, time.Now())

	_, authz, err := s.Backend.ResolveToken(req.Token)
	switch {
	case err != nil:
		return nil, err
	case authz != nil && authz.OperatorRead(nil) != acl.Allow:
		return nil, acl.ErrPermissionDenied
	}

	tenants, err := s.Backend.Store().TenantList()
	if err != nil {
		return nil, err
	}
	return &pbtenant.TenantListResponse{Tenants: tenants}, nil
}
