//go:build consulent

package partition

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-memdb"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

var (
	errFeatureNotAvailable = fmt.Errorf("admin partitions are not available until all servers in the datacenter support the feature")
	errNotPrimaryDC        = fmt.Errorf("admin partitions are only available in the primary datacenter")
)

// Service implements pbpartition.PartitionService to provide RPC operations for managing
// partitions.
type Service struct {
	Backend Backend
	Logger  hclog.Logger
}

var _ pbpartition.PartitionServiceServer = (*Service)(nil)

type Backend interface {
	// FeatureCheck if the features are allowed by the license. Returns an error
	// if the feature is not allowed.
	// FeatureCheck will also log a warning, so in some cases the error can be
	// ignored if the desire is to simply log a warning.
	FeatureCheck(features license.Features) error

	// InPrimaryDatacenter checks if the current server is in the PrimaryDatacenter.
	InPrimaryDatacenter() bool

	// ServersSupportPartitions returns true if all servers have been upgraded and
	// can accept writes for Partitions.
	ServersSupportPartitions() bool

	Forward(info structs.RPCInfo, f func(*grpc.ClientConn) error) (handled bool, err error)

	// TODO(acl-error-enhancements) This should be cleaned up when we cleanup resolver.Result
	ResolveToken(secretID string) (ACLAuthorizer, error)

	NamespaceWrite(req *pbnamespace.NamespaceWriteRequest) (*pbnamespace.Namespace, error)

	Store() Store
	Apply() Apply
}

// TODO(acl-error-enhancements) This should be removed up when we cleanup resolver.Result
type ACLAuthorizer interface {
	Identity() structs.ACLIdentity
	acl.Authorizer
}

// Store provides a read-only interface for querying Partition data.
type Store interface {
	PartitionRead(ws memdb.WatchSet, name string) (uint64, *pbpartition.Partition, error)
	PartitionList(ws memdb.WatchSet) (uint64, []*pbpartition.Partition, error)
	CanCreatePartitions(ws memdb.WatchSet) (bool, error)
}

// Apply provides a write-only interface for persisting Partition data.
type Apply interface {
	Write(req *pbpartition.PartitionWriteRequest) error
	Delete(req *pbpartition.PartitionDeleteRequest) error
}

func (s *Service) Read(
	ctx context.Context,
	req *pbpartition.PartitionReadRequest,
) (*pbpartition.PartitionResponse, error) {
	// Only warn for expiration of a read request
	_ = s.Backend.FeatureCheck(license.FeatureAdminPartitions)

	var resp *pbpartition.PartitionResponse
	handled, err := s.Backend.Forward(req, func(conn *grpc.ClientConn) error {
		var err error
		resp, err = pbpartition.NewPartitionServiceClient(conn).Read(ctx, req)
		return err
	})
	if handled || err != nil {
		return resp, err
	}

	defer metrics.MeasureSince([]string{"partition", "read"}, time.Now())

	// all partition names are case-insensitive so coerce to lower case
	partitionName := strings.ToLower(req.Name)

	authz, err := s.Backend.ResolveToken(req.Token())
	if err != nil {
		return nil, err
	}
	identity := authz.Identity()
	if identity != nil && identity.EnterpriseMetadata().PartitionOrDefault() == partitionName && identity.ID() != acl.AnonymousTokenID {
		// allow access for a token to read its own partition - except for the anonymous token.
		// todo(partitions): does this matter for partitions?
	} else if err := authz.ToAllowAuthorizer().OperatorReadAllowed(nil); err != nil {
		return nil, err
	}

	// TODO(partitions): handle blocking queries
	_, partition, err := s.Backend.Store().PartitionRead(nil, partitionName)
	if err != nil {
		return nil, err
	}
	return &pbpartition.PartitionResponse{Partition: partition}, nil
}

func (s *Service) Write(
	ctx context.Context,
	req *pbpartition.PartitionWriteRequest,
) (*pbpartition.Partition, error) {
	if err := s.Backend.FeatureCheck(license.FeatureAdminPartitions); err != nil {
		return nil, err
	}

	if !s.Backend.ServersSupportPartitions() {
		return nil, errFeatureNotAvailable
	}

	var resp *pbpartition.Partition
	handled, err := s.Backend.Forward(req, func(conn *grpc.ClientConn) error {
		var err error
		resp, err = pbpartition.NewPartitionServiceClient(conn).Write(ctx, req)
		return err
	})
	if handled || err != nil {
		return resp, err
	}

	defer metrics.MeasureSince([]string{"partition", "write"}, time.Now())

	if !s.Backend.InPrimaryDatacenter() {
		return nil, errNotPrimaryDC
	}

	// ensure all Partition names are lower case
	req.Partition.Name = strings.ToLower(req.Partition.Name)

	authz, err := s.Backend.ResolveToken(req.Token())

	if err != nil {
		return nil, err
	}
	if err := authz.ToAllowAuthorizer().OperatorWriteAllowed(nil); err != nil {
		return nil, err
	}

	if canPartition, err := s.Backend.Store().CanCreatePartitions(nil); err != nil {
		return nil, err
	} else if !canPartition {
		return nil, fmt.Errorf("partitions cannot be manipulated while datacenters are WAN federated")
	}

	if err := ValidateNameForWrite("Partition", req.Partition.Name); err != nil {
		return nil, err
	}

	if req.Partition.Name == pbnamespace.DefaultName && req.Partition.DisableGossip {
		return nil, fmt.Errorf("The default partition cannot have gossip disabled")
	}

	if !req.Partition.IsActive() {
		return nil, fmt.Errorf("Cannot set the DeletedAt attribute on partition %q - use Partition.Delete", req.Partition.Name)
	}

	_, existing, err := s.Backend.Store().PartitionRead(nil, req.Partition.Name)
	if err != nil {
		return nil, err
	}

	if existing != nil {
		// ensure we aren't writing to a deleted partition that is being cleaned up
		if !existing.IsActive() {
			return nil, fmt.Errorf("Partition %q has been marked for deletion and cannot be recreated until the deletion has finished.", req.Partition.Name)
		}
	}

	// TODO: separate types for Raft operations?
	req.WriteRequest = &pbcommon.WriteRequest{} // remove request data
	err = s.Backend.Apply().Write(req)
	if err != nil {
		return nil, fmt.Errorf("failed to apply Partition write request: %v", err)
	}

	_, partition, err := s.Backend.Store().PartitionRead(nil, req.Partition.Name)
	if err != nil {
		return nil, fmt.Errorf("failed admin partition lookup after applying the write request: %v", err)
	}
	return partition, nil
}

func (s *Service) Delete(
	ctx context.Context,
	req *pbpartition.PartitionDeleteRequest,
) (*emptypb.Empty, error) {
	if err := s.Backend.FeatureCheck(license.FeatureAdminPartitions); err != nil {
		return nil, err
	}

	if !s.Backend.ServersSupportPartitions() {
		return nil, errFeatureNotAvailable
	}

	handled, err := s.Backend.Forward(req, func(conn *grpc.ClientConn) error {
		_, err := pbpartition.NewPartitionServiceClient(conn).Delete(ctx, req)
		return err
	})
	if handled || err != nil {
		return &emptypb.Empty{}, err
	}

	defer metrics.MeasureSince([]string{"partition", "delete"}, time.Now())

	authz, err := s.Backend.ResolveToken(req.Token())
	if err != nil {
		return nil, err
	}
	if err := authz.ToAllowAuthorizer().OperatorWriteAllowed(nil); err != nil {
		return nil, err
	}

	req.Name = strings.ToLower(req.Name)
	if err := ValidateNameForDelete("Partition", req.Name); err != nil {
		return nil, err
	}

	_, existing, err := s.Backend.Store().PartitionRead(nil, req.Name)
	if err != nil {
		return nil, err
	}
	if existing == nil || !existing.IsActive() {
		// return early when the Partition doesn't exist or is already marked for deletion.
		return &emptypb.Empty{}, nil
	}

	deletionTime := time.Now().UTC()

	// we are using a write request due to needing to perform a deferred deletion
	// once all the partition's associated data has been removed. The Raft leader
	// will perform this and when done will raftApply the delete request.
	writeReq := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:      req.Name,
			DeletedAt: timestamppb.New(deletionTime),
		},
	}

	// TODO: separate types for Raft operations?
	err = s.Backend.Apply().Write(&writeReq)
	return &emptypb.Empty{}, err
}

func (s *Service) List(
	ctx context.Context,
	req *pbpartition.PartitionListRequest,
) (*pbpartition.PartitionListResponse, error) {
	// Only warn for expiration of a read request
	_ = s.Backend.FeatureCheck(license.FeatureAdminPartitions)

	var resp *pbpartition.PartitionListResponse
	handled, err := s.Backend.Forward(req, func(conn *grpc.ClientConn) error {
		var err error
		resp, err = pbpartition.NewPartitionServiceClient(conn).List(ctx, req)
		return err
	})
	if handled || err != nil {
		return resp, err
	}

	defer metrics.MeasureSince([]string{"partition", "list"}, time.Now())

	authz, err := s.Backend.ResolveToken(req.Token())
	if err != nil {
		return nil, err
	}
	if err := authz.ToAllowAuthorizer().OperatorReadAllowed(nil); err != nil {
		return nil, err
	}

	// TODO(partitions): handle blocking queries
	_, partitions, err := s.Backend.Store().PartitionList(nil)
	if err != nil {
		return nil, err
	}
	return &pbpartition.PartitionListResponse{Partitions: partitions}, nil
}
