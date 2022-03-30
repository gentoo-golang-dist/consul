//go:build consulent
// +build consulent

package consul

import (
	"errors"
	"fmt"
	"strings"
	"time"

	metrics "github.com/armon/go-metrics"
	"github.com/golang/protobuf/proto"
	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/grpc/private/services/partition"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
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
	if req.QueryOptions == nil {
		req.QueryOptions = &pbcommon.QueryOptions{}
	}
	if reply.QueryMeta == nil {
		reply.QueryMeta = &pbcommon.QueryMeta{}
	}

	// Only warn on read, and only for non-default namespaces because the
	// default namespace must exist.
	if req.Name != "" && !strings.EqualFold(req.Name, pbnamespace.DefaultName) {
		_ = n.srv.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true)
	}

	if done, err := n.srv.ForwardRPC("Namespace.Read", req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "read"}, time.Now())

	// all namespace names are case-insensitive so coerce to lower case
	nsName := strings.ToLower(req.Name)

	authz, err := n.srv.ACLResolver.ResolveToken(req.QueryOptions.Token)
	if err != nil {
		return err
	}

	identity := authz.ACLIdentity
	// Default the partition based on the token's meta
	if identity != nil && req.Partition == "" {
		req.Partition = identity.EnterpriseMetadata().PartitionOrDefault()
	}

	entMeta := structs.EnterpriseMeta{Partition: req.Partition}
	entMeta.Normalize()

	var authzContext acl.AuthorizerContext
	entMeta.FillAuthzContext(&authzContext)

	if identity != nil &&
		identity.EnterpriseMetadata().NamespaceOrDefault() == nsName &&
		identity.EnterpriseMetadata().PartitionOrDefault() == req.Partition &&
		identity.ID() != structs.ACLTokenAnonymousID {
		// allow access for a token to read its own namespace - except for the anonymous token.

	} else if authz.NamespaceRead(nsName, &authzContext) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	return n.srv.blockingQuery(req, reply,
		func(ws memdb.WatchSet, store *state.Store) error {
			q := state.Query{Value: nsName, EnterpriseMeta: structs.EnterpriseMeta{Partition: req.Partition}}
			index, ns, err := store.NamespaceRead(ws, q)
			if err != nil {
				return err
			}

			reply.QueryMeta.Index = index
			if ns == nil {
				return nil
			}

			reply.Namespace = ns
			return nil
		})
}

func (n *Namespace) Write(req *pbnamespace.NamespaceWriteRequest, reply *pbnamespace.Namespace) error {
	if req.TargetDatacenter == nil {
		req.TargetDatacenter = &pbcommon.TargetDatacenter{}
	}
	if req.WriteRequest == nil {
		req.WriteRequest = &pbcommon.WriteRequest{}
	}
	// Strict enforcement for write requests - if not licensed then the request will be denied
	if err := n.srv.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true); err != nil {
		return err
	}

	// ensure all namespace writes go to the primary DC
	req.TargetDatacenter.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Namespace.Write", req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "write"}, time.Now())

	// ensure all Namespace names are lower case
	req.Namespace.Name = strings.ToLower(req.Namespace.Name)

	authz, err := n.srv.ACLResolver.ResolveToken(req.WriteRequest.Token)
	if err != nil {
		return err
	}

	identity := authz.ACLIdentity

	// Default the partition based on the token's meta
	if identity != nil && req.Namespace.Partition == "" {
		req.Namespace.Partition = identity.EnterpriseMetadata().PartitionOrDefault()
	}

	entMeta := structs.EnterpriseMeta{Partition: req.Namespace.PartitionOrDefault()}
	entMeta.Normalize()

	var authzContext acl.AuthorizerContext
	entMeta.FillAuthzContext(&authzContext)

	if authz.NamespaceWrite(req.Namespace.Name, &authzContext) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	if err := partition.ValidateNameForWrite("Namespace", req.Namespace.Name); err != nil {
		return err
	}

	if err := structs.ValidateNamespaceMetadata(req.Namespace.Meta, false); err != nil {
		return err
	}

	store := n.srv.fsm.State()
	q := state.Query{
		Value:          req.Namespace.Name,
		EnterpriseMeta: structs.EnterpriseMeta{Partition: req.Namespace.Partition},
	}
	_, existing, err := store.NamespaceRead(nil, q)
	if err != nil {
		return err
	}

	if !req.Namespace.IsActive() {
		return fmt.Errorf("Cannot set the DeletedAt attribute on namespace %q - use Namespace.Delete", req.Namespace.Name)
	}

	if existing != nil {
		// ensure we aren't writing to a deleted namespace that is being cleaned up
		if !existing.IsActive() {
			return fmt.Errorf("Namespace %q has been marked for deletion and cannot be recreated until the deletion has finished.", req.Namespace.Name)
		}
	}

	if req.Namespace.ACLs != nil {
		// This enterprise meta must reference the default namespace because it is used to fetch policies and roles by name.
		// The query can't be done in the request namespace because that namespace doesn't exist yet.
		validMeta := structs.DefaultEnterpriseMetaInPartition(req.Namespace.Partition)

		defaultPolicies, err := n.resolveACLLinks(req.Namespace.ACLs.PolicyDefaults, func(name string) (string, error) {
			_, policy, err := store.ACLPolicyGetByName(nil, name, validMeta)
			if err != nil {
				return "", fmt.Errorf("Error looking up policy for name %q: %v", name, err)
			}

			if policy == nil {
				return "", fmt.Errorf("No such ACL policy with name %q", name)
			}

			return policy.ID, nil
		})
		if err != nil {
			return fmt.Errorf("Failed to resolve a default policy linked by name: %v", err)
		}

		// Ensure that the policies referenced by ID exist in the default namespace of the request partition.
		// This prevents namespaces from referencing policies that exist in other non-default namespaces or other partitions.
		for _, policy := range defaultPolicies {
			_, existing, err := store.ACLPolicyGetByID(nil, policy.ID, nil)
			if err != nil {
				return fmt.Errorf("Error looking up policy with id %q: %v", policy.ID, err)
			}
			if existing == nil {
				return fmt.Errorf("ACL Policy ID %q does not exist", policy.ID)
			}
			if !structs.EqualPartitions(existing.Partition, req.Namespace.Partition) {
				return fmt.Errorf(
					`Namespace "%s/%s" cannot reference ACL Policy ID %q in distinct partition/namespace: "%s/%s"`,
					req.Namespace.Partition, req.Namespace.Name,
					policy.ID,
					existing.Partition, existing.Namespace,
				)
			}
			var policyAuthCtx acl.AuthorizerContext
			existing.EnterpriseMeta.FillAuthzContext(&policyAuthCtx)

			if err := authz.ToAllowAuthorizer().ACLWriteAllowed(&policyAuthCtx); err != nil {
				return err
			}

		}

		req.Namespace.ACLs.PolicyDefaults = defaultPolicies

		// Ensure that the roles referenced by ID exist in the default namespace of the request partition.
		// This prevents namespaces from referencing roles that exist in other non-default namespaces or other partitions.
		defaultRoles, err := n.resolveACLLinks(req.Namespace.ACLs.RoleDefaults, func(name string) (string, error) {
			_, role, err := store.ACLRoleGetByName(nil, name, validMeta)
			if err != nil {
				return "", fmt.Errorf("Error looking up role for name %q: %v", name, err)
			}

			if role == nil {
				return "", fmt.Errorf("No such ACL role with name %q", name)
			}

			return role.ID, nil
		})
		if err != nil {
			return fmt.Errorf("Failed to resolve a default role linked by name: %v", err)
		}

		for _, role := range defaultRoles {
			_, existing, err := store.ACLRoleGetByID(nil, role.ID, nil)
			if err != nil {
				return fmt.Errorf("Error looking up role with id %q: %v", role.ID, err)
			}
			if existing == nil {
				return fmt.Errorf("ACL Role ID %q does not exist", role.ID)
			}
			if !structs.EqualPartitions(existing.Partition, req.Namespace.Partition) {
				return fmt.Errorf(
					`Namespace "%s/%s" cannot reference ACL Role ID %q in distinct partition/namespace: "%s/%s"`,
					req.Namespace.Partition, req.Namespace.Name,
					role.ID,
					existing.Partition, existing.Namespace,
				)
			}
			var roleAuthCtx acl.AuthorizerContext
			existing.EnterpriseMeta.FillAuthzContext(&roleAuthCtx)

			if err := authz.ToAllowAuthorizer().ACLWriteAllowed(&roleAuthCtx); err != nil {
				return err
			}
		}
		req.Namespace.ACLs.RoleDefaults = defaultRoles
	}

	raftReq := pbnamespace.NamespaceRaftWriteRequest{
		Namespaces:         []*pbnamespace.Namespace{req.Namespace},
		AllowMissingACLIDs: false,
	}

	_, err = n.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Namespace write request: %v", err)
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
					EnterpriseMeta: structs.NewEnterpriseMetaWithPartition(req.Namespace.Partition, req.Namespace.Name),
				},
			},
		}

		raftReq.Policies[0].SetHash(true)

		// TODO(namespaces): what if we fail in between creating the namespace
		// and injecting the management policy?
		//
		// see: https://github.com/hashicorp/consul-enterprise/issues/1315

		_, err = n.srv.raftApplyMsgpack(structs.ACLPolicySetRequestType, &raftReq)
		if err != nil {
			// suppress errors regarding namespace-management ACL policy injection. If two requests to create
			// a namespace are issued at the same time its possible that the second request will attempt
			// to inject the policy but fail due to name collisions (the UUIDs will be different). In that case
			// we don't want to error in the RPC. I probably should have originally made this a single transaction
			// but now that namespaces have been released making it be that way would be backwards incompatible.
			// For now this is the best we can do.
			if !strings.Contains(err.Error(), "A policy with name \"namespace-management\" already exists") {
				return fmt.Errorf("failed to create namespace-management policy: %v", err)
			}
		}
	}

	n.srv.ACLResolver.cache.RemoveIdentity(namespaceIdentityID(req.Namespace.Name, req.Namespace.Partition))

	_, ns, err := store.NamespaceRead(nil, q)
	if err != nil {
		return fmt.Errorf("Failed namespace lookup after applying the write request: %v", err)
	}

	if ns != nil {
		reply.Reset()
		proto.Merge(reply, ns)
	}

	return nil
}

func (n *Namespace) Delete(req *pbnamespace.NamespaceDeleteRequest, reply *struct{}) error {
	// Strict enforcement for write request - if not licensed the request will be denied
	if err := n.srv.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true); err != nil {
		return err
	}

	// ensure all namespace writes go to the primary DC
	req.TargetDatacenter.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Namespace.Delete", req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "delete"}, time.Now())

	nsName := strings.ToLower(req.Name)

	authz, err := n.srv.ACLResolver.ResolveToken(req.WriteRequest.Token)
	if err != nil {
		return err
	}

	identity := authz.ACLIdentity

	// Default the partition based on the token's meta
	if identity != nil && req.Partition == "" {
		req.Partition = identity.EnterpriseMetadata().PartitionOrDefault()
	}

	entMeta := structs.EnterpriseMeta{Partition: req.Partition}
	entMeta.Normalize()

	var authzContext acl.AuthorizerContext
	entMeta.FillAuthzContext(&authzContext)

	if authz.NamespaceWrite(nsName, &authzContext) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	if err := partition.ValidateNameForDelete("Namespace", nsName); err != nil {
		return err
	}

	store := n.srv.fsm.State()
	q := state.Query{Value: nsName, EnterpriseMeta: structs.EnterpriseMeta{Partition: req.Partition}}
	_, existing, err := store.NamespaceRead(nil, q)
	if err != nil {
		return err
	}

	if existing == nil || !existing.IsActive() {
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
				Partition: req.Partition,
				DeletedAt: structs.TimeToProto(deletionTime),
			},
		},
	}

	_, err = n.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Namespace delete request: %v", err)
	}

	part := structs.PartitionOrDefault(req.Partition)
	n.srv.ACLResolver.cache.RemoveIdentity(namespaceIdentityID(req.Name, part))
	return nil
}

func (n *Namespace) List(req *pbnamespace.NamespaceListRequest, reply *pbnamespace.NamespacesResponse) error {
	if reply.QueryMeta == nil {
		reply.QueryMeta = &pbcommon.QueryMeta{}
	}

	// Only warn for expiration of a read request
	_ = n.srv.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true)

	if done, err := n.srv.ForwardRPC("Namespace.List", req, reply); done {
		return err
	}

	if !n.srv.DatacenterSupportsNamespaces() {
		return namespacesNotEnabled
	}

	defer metrics.MeasureSince([]string{"namespace", "list"}, time.Now())

	authz, err := n.srv.ACLResolver.ResolveToken(req.QueryOptions.Token)
	if err != nil {
		return err
	}

	identity := authz.ACLIdentity

	// Default the partition based on the token's meta
	if identity != nil && req.Partition == "" {
		req.Partition = identity.EnterpriseMetadata().PartitionOrDefault()
	}

	identityNS := ""
	// only want to allow listing the ns based on the token for non-anon tokens
	if identity != nil && identity.ID() != structs.ACLTokenAnonymousID {
		identityNS = identity.EnterpriseMetadata().NamespaceOrDefault()
	}

	entMeta := structs.EnterpriseMeta{Partition: req.Partition}
	entMeta.Normalize()

	var authzContext acl.AuthorizerContext
	entMeta.FillAuthzContext(&authzContext)

	return n.srv.blockingQuery(req, reply,
		func(ws memdb.WatchSet, state *state.Store) error {
			index, namespaces, err := state.NamespaceList(ws, req.Partition)
			if err != nil {
				return err
			}

			reply.QueryMeta.Index = index

			filtered := make([]*pbnamespace.Namespace, 0, len(namespaces))
			for _, ns := range namespaces {
				if identityNS == ns.Name ||
					authz.NamespaceRead(ns.Name, &authzContext) == acl.Allow {

					filtered = append(filtered, ns)
				}
			}
			reply.QueryMeta.ResultsFilteredByACLs = len(filtered) != len(namespaces)
			reply.Namespaces = filtered
			return nil
		})
}

func (n *Namespace) UpdateDeletionStatus(req *pbnamespace.NamespaceDeletionStatusUpdate, reply *struct{}) error {
	// ensure all namespace deletion status updates go to the primary DC
	req.TargetDatacenter.Datacenter = n.srv.config.PrimaryDatacenter

	if done, err := n.srv.ForwardRPC("Namespace.UpdateDeletionStatus", req, reply); done {
		return err
	}

	defer metrics.MeasureSince([]string{"namespace", "delete"}, time.Now())

	nsName := strings.ToLower(req.Name)

	authz, err := n.srv.ACLResolver.ResolveToken(req.WriteRequest.Token)
	if err != nil {
		return err
	}

	identity := authz.ACLIdentity
	entMeta := structs.EnterpriseMeta{Partition: req.Partition}
	entMeta.Normalize()

	var authzContext acl.AuthorizerContext
	entMeta.FillAuthzContext(&authzContext)

	// Default the partition based on the token's meta
	if identity != nil && req.Partition == "" {
		req.Partition = identity.EnterpriseMetadata().PartitionOrDefault()
	}

	if authz.NamespaceWrite(nsName, &authzContext) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	store := n.srv.fsm.State()
	q := state.Query{Value: nsName, EnterpriseMeta: structs.EnterpriseMeta{Partition: req.Partition}}
	_, existing, err := store.NamespaceDeletionStatus(nil, q)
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
		Partition:         req.Partition,
		UpdatedDatacenter: req.UpdatedDatacenter,
		Status:            req.Status,
	}

	_, err = n.srv.raftApplyProtobuf(structs.NamespaceDeletionStatusRequestType, &raftReq)
	if err != nil {
		return fmt.Errorf("Failed to apply Namespace deletion progress update request: %v", err)
	}
	return nil
}

func (n *Namespace) resolveACLLinks(links []*pbacl.ACLLink, getID func(name string) (string, error)) ([]*pbacl.ACLLink, error) {
	var resolved []*pbacl.ACLLink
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
