//go:build consulent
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
	"github.com/hashicorp/go-memdb"
	"google.golang.org/grpc"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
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

	// TODO: a single interface for all these ResolveToken functions, share with subscribe.go
	ResolveToken(secretID string) (structs.ACLIdentity, acl.Authorizer, error)

	NamespaceWrite(req *pbnamespace.NamespaceWriteRequest) (*pbnamespace.Namespace, error)

	Store() Store
	Apply() Apply
}

// Store provides a read-only interface for querying Partition data.
type Store interface {
	PartitionRead(ws memdb.WatchSet, name string) (uint64, *pbpartition.AdminPartition, error)
	PartitionList(ws memdb.WatchSet) (uint64, []*pbpartition.AdminPartition, error)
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
) (*pbpartition.AdminPartition, error) {
	if err := s.Backend.FeatureCheck(license.FeatureAdminPartitions); err != nil {
		return nil, err
	}

	if !s.Backend.ServersSupportPartitions() {
		return nil, errFeatureNotAvailable
	}

	var resp *pbpartition.AdminPartition
	handled, err := s.Backend.Forward(req, func(conn *grpc.ClientConn) error {
		var err error
		resp, err = pbpartition.NewPartitionServiceClient(conn).Write(ctx, req)
		return err
	})
	if handled || err != nil {
		return resp, err
	}

	defer metrics.MeasureSince([]string{"admin-partition", "write"}, time.Now())

	if !s.Backend.InPrimaryDatacenter() {
		return nil, errNotPrimaryDC
	}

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

	_, existing, err := s.Backend.Store().PartitionRead(nil, req.Partition.Name)
	if err != nil {
		return nil, err
	}

	// TODO: separate types for Raft operations?
	writeReqCopy := req.WriteRequest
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
			WriteRequest: writeReqCopy,
		}
		if _, err := s.Backend.NamespaceWrite(nsReq); err != nil {
			return nil, fmt.Errorf("failed to create default namespace: %w", err)
		}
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
) (*types.Empty, error) {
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
		return &types.Empty{}, err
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

	_, existing, err := s.Backend.Store().PartitionRead(nil, req.Name)
	if err != nil {
		return nil, err
	}
	if existing == nil || (existing.DeletedAt != nil && !existing.DeletedAt.IsZero()) {
		// return early when the Partition doesn't exist or is already marked for deletion.
		return &types.Empty{}, nil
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

	defer metrics.MeasureSince([]string{"admin-partition", "list"}, time.Now())

	_, authz, err := s.Backend.ResolveToken(req.Token)
	switch {
	case err != nil:
		return nil, err
	case authz != nil && authz.OperatorRead(nil) != acl.Allow:
		return nil, acl.ErrPermissionDenied
	}

	// TODO(partitions): handle blocking queries
	_, partitions, err := s.Backend.Store().PartitionList(nil)
	if err != nil {
		return nil, err
	}
	return &pbpartition.PartitionListResponse{Partitions: partitions}, nil
}
