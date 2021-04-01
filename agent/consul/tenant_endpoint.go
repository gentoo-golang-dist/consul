package consul

import (
	"fmt"
	"strings"
	"time"

	"github.com/armon/go-metrics"
	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbtenant"
)

type Tenant struct {
	srv *Server
}

func (n *Tenant) Read(req *pbtenant.TenantReadRequest, reply *pbtenant.TenantResponse) error {
	// Only warn for expiration of a read request
	_ = n.srv.FeatureCheck(license.FeatureNamespaces, false, true)

	if done, err := n.srv.ForwardRPC("Tenant.Read", req, req, reply); done {
		return err
	}

	// todo(tenants): reuse namespaces check for tenants
	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"tenant", "read"}, time.Now())

	// all tenant names are case-insensitive so coerce to lower case
	tenantName := strings.ToLower(req.Name)

	if identity, authz, err := n.srv.ResolveTokenToIdentityAndAuthorizer(req.Token); err != nil {
		return err
	} else if identity != nil && identity.EnterpriseMetadata().TenantOrDefault() == tenantName && identity.ID() != structs.ACLTokenAnonymousID {
		// allow access for a token to read its own tenant - except for the anonymous token.
		// todo(tenants): does this matter for tenants?
	} else if authz != nil && authz.OperatorRead(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	return n.srv.blockingQuery(req, reply,
		func(ws memdb.WatchSet, state *state.Store) error {
			index, tenant, err := state.TenantRead(ws, tenantName)
			if err != nil {
				return err
			}

			reply.Index = index
			if tenant == nil {
				return nil
			}

			reply.Tenant = tenant
			return nil
		})
}

func (n *Tenant) Write(req *pbtenant.TenantWriteRequest, reply *pbtenant.Tenant) error {
	// Strict enforcement for write requests - if not licensed then the request will be denied
	if err := n.srv.FeatureCheck(license.FeatureNamespaces, false, true); err != nil {
		return err
	}

	// ensure all tenant writes go to the primary DC
	req.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Tenant.Write", req, req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"tenant", "write"}, time.Now())

	// ensure all Tenant names are lower case
	req.Tenant.Name = strings.ToLower(req.Tenant.Name)

	if authz, err := n.srv.ResolveToken(req.Token); err != nil {
		return err
	} else if authz != nil && authz.OperatorWrite(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	if err := validateTenancyEntityWrite("Tenant", req.Tenant.Name); err != nil {
		return err
	}

	if err := structs.ValidateTenantMetadata(req.Tenant.Meta, false); err != nil {
		return err
	}

	state := n.srv.fsm.State()
	_, existing, err := state.TenantRead(nil, req.Tenant.Name)
	if err != nil {
		return err
	}

	// todo(tenants): handle deferred deletes for tenants

	raftReq := pbtenant.TenantRaftWriteRequest{
		Tenants: []*pbtenant.Tenant{&req.Tenant},
	}

	respRaw, err := n.srv.raftApplyProtobuf(structs.TenantWriteRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Tenant write request: %v", err)
	}

	if respErr, ok := respRaw.(error); ok {
		return respErr
	}

	// If we're creating a new Tenant, create the default namespace for that tenant along with the management
	// policy for that default namespace.
	if existing == nil && req.Tenant.Name != pbtenant.DefaultName {
		raftNamespaceReq := pbnamespace.NamespaceRaftWriteRequest{
			Namespaces: []*pbnamespace.Namespace{&pbnamespace.Namespace{
				Name:           pbnamespace.DefaultName,
				EnterpriseMeta: pbcommon.EnterpriseMeta{Tenant: req.Tenant.Name},
			}},
			AllowMissingACLIDs: false,
		}

		respRaw, err := n.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &raftNamespaceReq)
		if err != nil {
			return fmt.Errorf("Failed to apply Namespace write request: %v", err)
		}

		if respErr, ok := respRaw.(error); ok {
			return respErr
		}

		// todo(tenants): pull out this code to reuse with Namespace.Write
		policyID, err := lib.GenerateUUID(n.srv.checkPolicyUUID)
		if err != nil {
			return fmt.Errorf("Failed to generate tenant-management policy id: %v", err)
		}
		raftACLPolicyReq := structs.ACLPolicyBatchSetRequest{
			Policies: structs.ACLPolicies{
				&structs.ACLPolicy{
					ID:          policyID,
					Name:        "namespace-management",
					Description: "Default policy that grants all available privileges within a single namespace",
					Rules:       structs.ACLPolicyNamespaceManagement,
					Syntax:      acl.SyntaxCurrent,
					EnterpriseMeta: structs.EnterpriseMeta{
						Tenant:    req.Tenant.Name,
						Namespace: pbnamespace.DefaultName,
					},
				},
			},
		}

		raftACLPolicyReq.Policies[0].SetHash(true)

		raw, err := n.srv.raftApplyMsgpack(structs.ACLPolicySetRequestType, &raftACLPolicyReq)
		if err != nil {
			return fmt.Errorf("failed to create namespace-management policy: %v", err)
		}

		if respErr, ok := raw.(error); ok {
			// suppress errors regarding namespace-management ACL policy injection. If two requests to create
			// a namespace are issued at the same time its possible that the second request will attempt
			// to inject the policy but fail due to name collisions (the UUIDs will be different). In that case
			// we don't want to error in the RPC. I probably should have originally made this a single transaction
			// but now that namespaces have been released making it be that way would be backwards incompatible.
			// For now this is the best we can do.
			if !strings.Contains(respErr.Error(), "A policy with name \"namespace-management\" already exists") {
				return fmt.Errorf("failed to create namespace-management policy: %v", respErr)
			}
		}
	}

	n.srv.acls.cache.RemoveIdentity(namespaceIdentityID(req.Tenant.Name))

	_, ns, err := n.srv.fsm.State().TenantRead(nil, req.Tenant.Name)
	if err != nil {
		return fmt.Errorf("Failed namespace lookup after applying the write request: %v", err)
	}

	if ns != nil {
		*reply = *ns
	}

	return nil
}

func (n *Tenant) Delete(req *pbtenant.TenantDeleteRequest, reply *struct{}) error {
	// Strict enforcement for write request - if not licensed the request will be denied
	if err := n.srv.FeatureCheck(license.FeatureNamespaces, false, true); err != nil {
		return err
	}

	// ensure all tenant writes go to the primary DC
	req.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Tenant.Delete", req, req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"tenant", "delete"}, time.Now())

	tenantName := strings.ToLower(req.Name)

	if authz, err := n.srv.ResolveToken(req.Token); err != nil {
		return err
	} else if authz != nil && authz.OperatorWrite(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	if err := validateTenancyEntityDelete("Tenant", tenantName); err != nil {
		return err
	}

	// todo(tenants): handle deferred deletes for tenants

	// we are using a write request due to needing to perform a deferred deletion
	// once all the tenants associated data has been removed. The Raft leader
	// will perform this and when done will raftApply the TenantRaftDeleteRequest
	raftReq := pbtenant.TenantRaftWriteRequest{
		Tenants: []*pbtenant.Tenant{
			{
				Name: tenantName,
			},
		},
	}

	respRaw, err := n.srv.raftApplyProtobuf(structs.TenantWriteRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Namespace delete request: %v", err)
	}

	if respErr, ok := respRaw.(error); ok {
		return respErr
	}

	return nil
}

func (n *Tenant) List(req *pbtenant.TenantListRequest, reply *pbtenant.TenantsResponse) error {
	// Only warn for expiration of a read request
	_ = n.srv.FeatureCheck(license.FeatureNamespaces, false, true)

	if done, err := n.srv.ForwardRPC("Tenant.List", req, req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"tenant", "list"}, time.Now())

	if authz, err := n.srv.ResolveToken(req.Token); err != nil {
		return err
	} else if authz != nil && authz.OperatorRead(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	return n.srv.blockingQuery(req, reply,
		func(ws memdb.WatchSet, state *state.Store) error {
			index, tenants, err := state.TenantList(ws)
			if err != nil {
				return err
			}

			reply.Index = index
			reply.Tenants = tenants
			return nil
		})
}
