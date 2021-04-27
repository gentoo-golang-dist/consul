// +build consulent

package partition

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/armon/go-metrics"
	"github.com/gogo/protobuf/types"
	"github.com/hashicorp/go-hclog"
	"google.golang.org/grpc"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

// Server implements pbpartition.PartitionService to provide RPC operations for managing
// partitions.
type Server struct {
	Backend Backend
	Logger  hclog.Logger
}

var _ pbpartition.PartitionServiceServer = (*Server)(nil)

type Backend interface {
	// FeatureCheck if the features are allowed by the license. Returns an error
	// if the feature is not allowed.
	// FeatureCheck will also log a warning, so in some cases the error can be
	// ignored if the desire is to simply log a warning.
	FeatureCheck(features license.Features) error

	// ServersSupportPartitions returns true if all servers have been upgraded and
	// can accept writes for Partitions.
	ServersSupportPartitions() bool

	// ForwardToLeader checks if the current server is not the leader and forwards
	// the request to the leader if it is not.
	ForwardToLeader(f func(*grpc.ClientConn) error) (handled bool, err error)

	// TODO: a single interface for all these ResolveToken functions, share with subscribe.go
	ResolveToken(secretID string) (structs.ACLIdentity, acl.Authorizer, error)

	Store() Store
	Apply() Apply
}

// Store provides a read-only interface for querying Partition data.
//
// TODO: probably remove the WatchSet arguments in state.Store, since we don't
// need those anymore. I think they may have only been used for blocking queries.
// TODO: maybe also remove the max index return value?
type Store interface {
	PartitionRead(name string) (uint64, *pbpartition.AdminPartition, error)
	PartitionWrite(idx uint64, ns *pbpartition.AdminPartition) error
	PartitionList() (uint64, []*pbpartition.AdminPartition, error)

	ACLStore
}

type ACLStore interface {
	ACLPolicyBatchSet(idx uint64, policies structs.ACLPolicies) error
	ACLTokenBatchSet(idx uint64, tokens structs.ACLTokens, opts state.ACLTokenSetOptions) error
}

// Apply provides a write-only interface for persisting Partition data.
type Apply interface {
	Write(req *pbpartition.PartitionWriteRequest) error
	Delete(req *pbpartition.PartitionDeleteRequest) error
	NamespaceWrite(req *pbnamespace.NamespaceWriteRequest) (*pbnamespace.Namespace, error)
}

func (s *Server) Read(
	ctx context.Context,
	req *pbpartition.PartitionReadRequest,
) (*pbpartition.PartitionResponse, error) {
	// Only warn for expiration of a read request
	// TODO(partitions): update to the correct feature name
	_ = s.Backend.FeatureCheck(license.FeatureNamespaces)

	if req.RequireConsistent {
		var resp *pbpartition.PartitionResponse
		handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
			var err error
			resp, err = pbpartition.NewPartitionServiceClient(conn).Read(ctx, req)
			return err
		})
		if handled || err != nil {
			return resp, err
		}
	}

	defer metrics.MeasureSince([]string{"admin-partition", "read"}, time.Now())

	// all partition names are case-insensitive so coerce to lower case
	partitionName := strings.ToLower(req.Name)

	identity, authz, err := s.Backend.ResolveToken(req.Token)
	if err != nil {
		return nil, err
	}
	if identity != nil && identity.EnterpriseMetadata().PartitionOrDefault() == partitionName && identity.ID() != structs.ACLTokenAnonymousID {
		// allow access for a token to read its own partition - except for the anonymous token.
		// todo(partitions): does this matter for partitions?
	} else if authz != nil && authz.OperatorRead(nil) != acl.Allow {
		return nil, acl.ErrPermissionDenied
	}

	_, partition, err := s.Backend.Store().PartitionRead(partitionName)
	if err != nil {
		return nil, err
	}
	return &pbpartition.PartitionResponse{Partition: partition}, nil
}

var errFeatureNotAvailable = fmt.Errorf("admin partitions are not available until all servers in the datacenter supports the feature")

func (s *Server) Write(
	ctx context.Context,
	req *pbpartition.PartitionWriteRequest,
) (*pbpartition.AdminPartition, error) {
	// TODO(partitions): update to the correct feature name
	if err := s.Backend.FeatureCheck(license.FeatureNamespaces); err != nil {
		return nil, err
	}

	if !s.Backend.ServersSupportPartitions() {
		return nil, errFeatureNotAvailable
	}

	var resp *pbpartition.AdminPartition
	handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
		var err error
		resp, err = pbpartition.NewPartitionServiceClient(conn).Write(ctx, req)
		return err
	})
	if handled || err != nil {
		return resp, err
	}

	defer metrics.MeasureSince([]string{"admin-partition", "write"}, time.Now())

	// ensure all Partition names are lower case
	req.Partition.Name = strings.ToLower(req.Partition.Name)

	_, authz, err := s.Backend.ResolveToken(req.Token)
	switch {
	case err != nil:
		return nil, err
	case authz != nil && authz.OperatorWrite(nil) != acl.Allow:
		return nil, acl.ErrPermissionDenied
	}

	if err := ValidateNameForWrite("Partition", req.Partition.Name); err != nil {
		return nil, err
	}

	_, existing, err := s.Backend.Store().PartitionRead(req.Partition.Name)
	if err != nil {
		return nil, err
	}

	// todo(partitions): handle deferred deletes for partitions

	// TODO: separate types for Raft operations?
	req.WriteRequest = pbcommon.WriteRequest{} // remove request data
	err = s.Backend.Apply().Write(req)
	if err != nil {
		return nil, fmt.Errorf("failed to apply AdminPartition write request: %v", err)
	}

	// If this is creating a new partition, initialize it with the default namespace
	if existing == nil && req.Partition.Name != pbpartition.DefaultName {
		nsReq := &pbnamespace.NamespaceWriteRequest{
			Namespace: pbnamespace.Namespace{
				Name:      pbnamespace.DefaultName,
				Partition: req.Partition.Name,
			},
			WriteRequest: req.WriteRequest,
		}
		if _, err := s.Backend.Apply().NamespaceWrite(nsReq); err != nil {
			return nil, fmt.Errorf("failed to create default namespace: %w", err)
		}
	}

	_, partition, err := s.Backend.Store().PartitionRead(req.Partition.Name)
	if err != nil {
		return nil, fmt.Errorf("failed admin partition lookup after applying the write request: %v", err)
	}
	return partition, nil
}

func (s *Server) Delete(
	ctx context.Context,
	req *pbpartition.PartitionDeleteRequest,
) (*types.Empty, error) {
	// TODO(partitions): update to the correct feature name
	if err := s.Backend.FeatureCheck(license.FeatureNamespaces); err != nil {
		return nil, err
	}

	if !s.Backend.ServersSupportPartitions() {
		return nil, errFeatureNotAvailable
	}

	handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
		_, err := pbpartition.NewPartitionServiceClient(conn).Delete(ctx, req)
		return err
	})
	if handled || err != nil {
		return nil, err
	}

	defer metrics.MeasureSince([]string{"admin-partition", "delete"}, time.Now())

	_, authz, err := s.Backend.ResolveToken(req.Token)
	switch {
	case err != nil:
		return nil, err
	case authz != nil && authz.OperatorWrite(nil) != acl.Allow:
		return nil, acl.ErrPermissionDenied
	}

	req.Name = strings.ToLower(req.Name)
	if err := ValidateNameForDelete("Partition", req.Name); err != nil {
		return nil, err
	}

	_, existing, err := s.Backend.Store().PartitionRead(req.Name)
	if err != nil {
		return nil, err
	}
	if existing == nil || (existing.DeletedAt != nil && !existing.DeletedAt.IsZero()) {
		// return early when the Namespace doesn't exist or is already marked for deletion.
		return nil, nil
	}

	deletionTime := time.Now().UTC()

	// we are using a write request due to needing to perform a deferred deletion
	// once all the partition's associated data has been removed. The Raft leader
	// will perform this and when done will raftApply the delete request.
	writeReq := pbpartition.PartitionWriteRequest{
		Partition: pbpartition.AdminPartition{
			Name:      req.Name,
			DeletedAt: &deletionTime,
		},
	}

	// TODO: separate types for Raft operations?
	err = s.Backend.Apply().Write(&writeReq)
	return &types.Empty{}, err
}

func (s *Server) List(
	ctx context.Context,
	req *pbpartition.PartitionListRequest,
) (*pbpartition.PartitionListResponse, error) {
	// Only warn for expiration of a read request
	// TODO(partitions): update to the correct feature name
	_ = s.Backend.FeatureCheck(license.FeatureNamespaces)

	if req.RequireConsistent {
		var resp *pbpartition.PartitionListResponse
		handled, err := s.Backend.ForwardToLeader(func(conn *grpc.ClientConn) error {
			var err error
			resp, err = pbpartition.NewPartitionServiceClient(conn).List(ctx, req)
			return err
		})
		if handled || err != nil {
			return resp, err
		}
	}

	defer metrics.MeasureSince([]string{"admin-partition", "list"}, time.Now())

	_, authz, err := s.Backend.ResolveToken(req.Token)
	switch {
	case err != nil:
		return nil, err
	case authz != nil && authz.OperatorRead(nil) != acl.Allow:
		return nil, acl.ErrPermissionDenied
	}

	_, partitions, err := s.Backend.Store().PartitionList()
	if err != nil {
		return nil, err
	}
	return &pbpartition.PartitionListResponse{Partitions: partitions}, nil
}
