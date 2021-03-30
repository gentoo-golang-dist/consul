// +build consulent

package consul

import (
	"errors"
	"fmt"
	"strings"
	"time"

	metrics "github.com/armon/go-metrics"
	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbservice"
)

type Namespace struct {
	srv *Server
}

const (
	namespacesNotEnabledMessage = "Namespaces are currently disabled until all servers in the datacenter supports the feature"
)

var (
	namespacesNotEnabled = errors.New(namespacesNotEnabledMessage)
)

func (n *Namespace) Read(req *pbnamespace.NamespaceReadRequest, reply *pbnamespace.NamespaceResponse) error {
	// Only warn for expiration of a read request
	_ = n.srv.FeatureCheck(license.FeatureNamespaces, false, true)

	if done, err := n.srv.ForwardRPC("Namespace.Read", req, req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "read"}, time.Now())

	// all namespace names are case-insensitive so coerce to lower case
	nsName := strings.ToLower(req.Name)

	if identity, authz, err := n.srv.ResolveTokenToIdentityAndAuthorizer(req.Token); err != nil {
		return err
	} else if identity != nil && identity.EnterpriseMetadata().NamespaceOrDefault() == nsName && identity.ID() != structs.ACLTokenAnonymousID {
		// allow access for a token to read its own namespace - except for the anonymous token.
	} else if authz != nil && authz.NamespaceRead(nsName, nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	return n.srv.blockingQuery(req, reply,
		func(ws memdb.WatchSet, state *state.Store) error {
			entMeta := pbservice.EnterpriseMetaToStructs(req.EnterpriseMeta)
			index, ns, err := state.NamespaceRead(ws, nsName, &entMeta)
			if err != nil {
				return err
			}

			reply.Index = index
			if ns == nil {
				return nil
			}

			reply.Namespace = ns
			return nil
		})
}

func (n *Namespace) Write(req *pbnamespace.NamespaceWriteRequest, reply *pbnamespace.Namespace) error {
	// Strict enforcement for write requests - if not licensed then the request will be denied
	if err := n.srv.FeatureCheck(license.FeatureNamespaces, false, true); err != nil {
		return err
	}

	// ensure all namespace writes go to the primary DC
	req.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Namespace.Write", req, req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "write"}, time.Now())

	// ensure all Namespace names are lower case
	req.Namespace.Name = strings.ToLower(req.Namespace.Name)

	if authz, err := n.srv.ResolveToken(req.Token); err != nil {
		return err
	} else if authz != nil && authz.NamespaceWrite(req.Namespace.Name, nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	if err := validateNamespaceWrite(req.Namespace.Name); err != nil {
		return err
	}

	if err := structs.ValidateNamespaceMetadata(req.Namespace.Meta, false); err != nil {
		return err
	}

	state := n.srv.fsm.State()
	entMeta := pbservice.EnterpriseMetaToStructs(req.Namespace.EnterpriseMeta)
	_, existing, err := state.NamespaceRead(nil, req.Namespace.Name, &entMeta)
	if err != nil {
		return err
	}

	if req.Namespace.DeletedAt != nil && !req.Namespace.DeletedAt.IsZero() {
		return fmt.Errorf("Cannot set the DeletedAt attribute on namespace %q - use Namespace.Delete", req.Namespace.Name)
	}

	if existing != nil {
		// ensure we aren't writing to a deleted namespace that is being cleaned up
		if existing.DeletedAt != nil && !existing.DeletedAt.IsZero() {
			return fmt.Errorf("Namespace %q has been marked for deletion and cannot be recreated until the deletion has finished.", req.Namespace.Name)
		}
	}

	if req.Namespace.ACLs != nil {
		defaultPolicies, err := n.resolveACLLinks(req.Namespace.ACLs.PolicyDefaults, func(name string) (string, error) {
			_, policy, err := state.ACLPolicyGetByName(nil, name, structs.DefaultEnterpriseMeta())
			if err != nil {
				return "", fmt.Errorf("Error lookup up policy for name %q: %v", name, err)
			}

			if policy == nil {
				return "", fmt.Errorf("No such ACL policy with name %q", name)
			}

			return policy.ID, nil
		})

		if err != nil {
			return fmt.Errorf("Failed to resolve a default policy linked by name: %v", err)
		}

		req.Namespace.ACLs.PolicyDefaults = defaultPolicies

		defaultRoles, err := n.resolveACLLinks(req.Namespace.ACLs.RoleDefaults, func(name string) (string, error) {
			_, role, err := state.ACLRoleGetByName(nil, name, structs.DefaultEnterpriseMeta())
			if err != nil {
				return "", fmt.Errorf("Error lookup up role for name %q: %v", name, err)
			}

			if role == nil {
				return "", fmt.Errorf("No such ACL role with name %q", name)
			}

			return role.ID, nil
		})

		if err != nil {
			return fmt.Errorf("Failed to resolve a default role linked by name: %v", err)
		}
		req.Namespace.ACLs.RoleDefaults = defaultRoles
	}

	raftReq := pbnamespace.NamespaceRaftWriteRequest{
		Namespaces:         []*pbnamespace.Namespace{&req.Namespace},
		AllowMissingACLIDs: false,
	}

	respRaw, err := n.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Namespace write request: %v", err)
	}

	if respErr, ok := respRaw.(error); ok {
		return respErr
	}

	if existing == nil && req.Namespace.Name != pbnamespace.DefaultName {
		policyID, err := lib.GenerateUUID(n.srv.checkPolicyUUID)
		if err != nil {
			return fmt.Errorf("Failed to generate namespace-management policy id: %v", err)
		}
		raftReq := structs.ACLPolicyBatchSetRequest{
			Policies: structs.ACLPolicies{
				&structs.ACLPolicy{
					ID:             policyID,
					Name:           "namespace-management",
					Description:    "Default policy that grants all available privileges within a single namespace",
					Rules:          structs.ACLPolicyNamespaceManagement,
					Syntax:         acl.SyntaxCurrent,
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: req.Namespace.Name},
				},
			},
		}

		raftReq.Policies[0].SetHash(true)

		raw, err := n.srv.raftApplyMsgpack(structs.ACLPolicySetRequestType, &raftReq)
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

	n.srv.acls.cache.RemoveIdentity(namespaceIdentityID(req.Namespace.Name))

	_, ns, err := n.srv.fsm.State().NamespaceRead(nil, req.Namespace.Name, &entMeta)
	if err != nil {
		return fmt.Errorf("Failed namespace lookup after applying the write request: %v", err)
	}

	if ns != nil {
		*reply = *ns
	}

	return nil
}

func (n *Namespace) Delete(req *pbnamespace.NamespaceDeleteRequest, reply *struct{}) error {
	// Strict enforcement for write request - if not licensed the request will be denied
	if err := n.srv.FeatureCheck(license.FeatureNamespaces, false, true); err != nil {
		return err
	}

	// ensure all namespace writes go to the primary DC
	req.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Namespace.Delete", req, req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "delete"}, time.Now())

	nsName := strings.ToLower(req.Name)

	if authz, err := n.srv.ResolveToken(req.Token); err != nil {
		return err
	} else if authz != nil && authz.NamespaceWrite(nsName, nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	if err := validateNamespaceDelete(nsName); err != nil {
		return err
	}

	state := n.srv.fsm.State()
	entMeta := pbservice.EnterpriseMetaToStructs(req.EnterpriseMeta)
	_, existing, err := state.NamespaceRead(nil, nsName, &entMeta)
	if err != nil {
		return err
	}

	if existing == nil || (existing.DeletedAt != nil && !existing.DeletedAt.IsZero()) {
		// return early when the Namespace doesn't exist or is already marked for deletion.
		return nil
	}

	deletionTime := time.Now().UTC()

	// we are using a write request due to needing to perform a deferred deletion
	// once all the namespaces associated data has been removed. The Raft leader
	// will perform this and when done will raftApply the NamespaceRaftDeleteRequest
	raftReq := pbnamespace.NamespaceRaftWriteRequest{
		Namespaces: []*pbnamespace.Namespace{
			{
				Name:      nsName,
				DeletedAt: &deletionTime,
			},
		},
	}

	respRaw, err := n.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Namespace delete request: %v", err)
	}

	if respErr, ok := respRaw.(error); ok {
		return respErr
	}

	n.srv.acls.cache.RemoveIdentity(namespaceIdentityID(req.Name))

	return nil
}

func (n *Namespace) List(req *pbnamespace.NamespaceListRequest, reply *pbnamespace.NamespacesResponse) error {
	// Only warn for expiration of a read request
	_ = n.srv.FeatureCheck(license.FeatureNamespaces, false, true)

	if done, err := n.srv.ForwardRPC("Namespace.List", req, req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "list"}, time.Now())

	identity, authz, err := n.srv.ResolveTokenToIdentityAndAuthorizer(req.Token)
	if err != nil {
		return err
	}

	identityNS := ""
	// only want to allow listing the ns based on the token for non-anon tokens
	if identity != nil && identity.ID() != structs.ACLTokenAnonymousID {
		identityNS = identity.EnterpriseMetadata().NamespaceOrDefault()
	}

	return n.srv.blockingQuery(req, reply,
		func(ws memdb.WatchSet, state *state.Store) error {
			entMeta := pbservice.EnterpriseMetaToStructs(req.EnterpriseMeta)
			index, namespaces, err := state.NamespaceList(ws, &entMeta)
			if err != nil {
				return err
			}

			reply.Index = index

			filtered := make([]*pbnamespace.Namespace, 0, len(namespaces))
			for _, ns := range namespaces {
				if identityNS == ns.Name ||
					authz == nil ||
					authz.NamespaceRead(ns.Name, nil) == acl.Allow {

					filtered = append(filtered, ns)
				}
			}
			reply.Namespaces = filtered
			return nil
		})
}

func (n *Namespace) UpdateDeletionStatus(req *pbnamespace.NamespaceDeletionStatusUpdate, reply *struct{}) error {
	// ensure all namespace deletion status updates go to the primary DC
	req.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Namespace.UpdateDeletionStatus", req, req, reply); done {
		return err
	}

	defer metrics.MeasureSince([]string{"namespace", "delete"}, time.Now())

	nsName := strings.ToLower(req.Name)

	if authz, err := n.srv.ResolveToken(req.Token); err != nil {
		return err
	} else if authz != nil && authz.NamespaceWrite(nsName, nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	state := n.srv.fsm.State()
	entMeta := pbservice.EnterpriseMetaToStructs(req.EnterpriseMeta)
	_, existing, err := state.NamespaceDeletionStatus(nil, nsName, &entMeta)
	if err != nil {
		return err
	}

	// no longer being deleted for whatever reason so we are not tracking the statuses.
	// in practice this shouldn't happen but we don't want to segfault if it were to
	// happen.
	if existing == nil {
		return nil
	}

	raftReq := pbnamespace.NamespaceRaftDeletionStatusUpdate{
		Name:              nsName,
		UpdatedDatacenter: req.UpdatedDatacenter,
		Status:            req.Status,
		// TODO(tenants): set tenant value here as well?
	}

	respRaw, err := n.srv.raftApplyProtobuf(structs.NamespaceDeletionStatusRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Namespace deletion progress update request: %v", err)
	}

	if respErr, ok := respRaw.(error); ok {
		return respErr
	}

	return nil
}

func validateNamespaceWrite(name string) error {
	switch name {
	case "system", "universal", "consul", "operator", "root":
		return fmt.Errorf("Namespace %q is reserved for future internal use", name)
	default:
		if !acl.IsValidNamespace(name) {
			return fmt.Errorf("Namespace name %q is not a valid DNS hostname", name)
		}
		return nil
	}
}

func validateNamespaceDelete(name string) error {
	switch name {
	case "system", "universal", "consul", "operator", "root":
		return fmt.Errorf("Namespace %q is reserved for future internal use.", name)
	case pbnamespace.DefaultName:
		return fmt.Errorf("The %q namespace is not allowed to be deleted.", pbnamespace.DefaultName)
	default:
		if !acl.IsValidNamespace(name) {
			return fmt.Errorf("Namespace name %q is not a valid DNS hostname", name)
		}
		return nil
	}
}

func (n *Namespace) resolveACLLinks(links []pbacl.ACLLink, getID func(name string) (string, error)) ([]pbacl.ACLLink, error) {
	var resolved []pbacl.ACLLink
	linkIDs := make(map[string]struct{})

	// Validate all the link names and convert them to IDs
	for _, link := range links {
		if link.ID == "" {
			linkID, err := getID(link.Name)
			if err != nil {
				return nil, err
			}
			link.ID = linkID
		}

		// Do not store the link name within raft/memdb as its likely to become out of date.
		link.Name = ""

		// dedup the link ids
		if _, ok := linkIDs[link.ID]; !ok {
			resolved = append(resolved, link)
			linkIDs[link.ID] = struct{}{}
		}
	}

	return resolved, nil
}
