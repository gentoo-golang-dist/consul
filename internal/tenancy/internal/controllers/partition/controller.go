//go:build consulent

package partition

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

const (
	StatusKey = "consul.io/partition-controller"

	// Conditions
	ConditionAccepted = "accepted"

	// Reasons

	// Partition OK
	AcceptedOKReason = "Ok"
	// Failed to ensure default namespace exists/created.
	EnsureDefaultNamespaceFailed = "EnsureDefaultNamespaceFailed"
	// Failed to ensure finalizer key exists/created.
	EnsureHasFinalizerFailed = "EnsureHasFinalizerFailed"
)

func Controller() controller.Controller {
	return controller.ForType(pbtenancy.PartitionType).
		WithReconciler(&Reconciler{})
}

type Reconciler struct {
}

// Reconcile is responsible for reconciling a partition resource.
//   - When a partition is created, ensure that is has a finalizer key for cleanup
//     and a default namespace for tenants to reside.
//   - When a parition is marked for deletion, ensure that all its tenants are deleted.
func (r *Reconciler) Reconcile(ctx context.Context, rt controller.Runtime, req controller.Request) error {
	rt.Logger = rt.Logger.With("resource", req.ID.Name, "controller", "partition")
	rt.Logger.Debug("reconciling...")

	// Never reconcile the default partition. Even though users and controllers
	// are blocked from writing to it, it will get reconciled on snapshot restore
	// and should just be ignored.
	if req.ID.Name == resource.DefaultPartitionName {
		rt.Logger.Trace("skipping reconcile of default partition")
		return nil
	}

	// Read partition to make sure we have the latest version.
	rsp, err := rt.Client.Read(ctx, &pbresource.ReadRequest{Id: req.ID})
	switch {
	case status.Code(err) == codes.NotFound:
		// Partition deleted - nothing to do.
		rt.Logger.Trace("partition not found, nothing to do")
		return nil
	case err != nil:
		rt.Logger.Error("failed read", "error", err)
		return err
	}
	res := rsp.Resource

	if resource.IsMarkedForDeletion(res) {
		return ensureDeleted(ctx, rt, res)
	}

	if err = ensureHasFinalizer(ctx, rt, res); err != nil {
		return err
	}

	if err = ensureHasDefaultNamespace(ctx, rt, res); err != nil {
		return err
	}

	return nil
}

func ensureHasFinalizer(ctx context.Context, rt controller.Runtime, res *pbresource.Resource) error {
	if resource.HasFinalizer(res, StatusKey) {
		rt.Logger.Trace("already has finalizer")
		return nil
	}

	// Finalizer hasn't been written, so add it.
	resource.AddFinalizer(res, StatusKey)
	_, err := rt.Client.Write(ctx, &pbresource.WriteRequest{Resource: res})
	if err != nil {
		rt.Logger.Error("failed adding finalizer", "error", err)
		condition := &pbresource.Condition{
			Type:    ConditionAccepted,
			State:   pbresource.Condition_STATE_FALSE,
			Reason:  EnsureHasFinalizerFailed,
			Message: err.Error(),
		}
		// Write status
		_, err = rt.Client.WriteStatus(ctx, &pbresource.WriteStatusRequest{
			Id:  res.Id,
			Key: StatusKey,
			Status: &pbresource.Status{
				ObservedGeneration: res.Generation,
				Conditions:         []*pbresource.Condition{condition},
			},
		})
		if err != nil {
			rt.Logger.Error("failed writing status", "error", err)
			return err
		}
		return err
	}
	rt.Logger.Trace("added finalizer")
	return err
}

func ensureHasDefaultNamespace(ctx context.Context, rt controller.Runtime, res *pbresource.Resource) error {
	var condition *pbresource.Condition

	// Make sure "default" namespace in partition exists. If not, create it.
	_, err := rt.Client.Read(ctx, &pbresource.ReadRequest{
		Id: &pbresource.ID{
			Name: resource.DefaultNamespaceName,
			Type: pbtenancy.NamespaceType,
			Tenancy: &pbresource.Tenancy{
				Partition: res.Id.Name,
				// TODO: Remove when peer tenancy introduced
				PeerName: resource.DefaultPeerName,
			},
		},
	})

	// Default namespace already exists, nothing to do
	if err == nil {
		rt.Logger.Trace("already has default namespace")
		return nil
	}

	// Some other error, retry later
	if status.Code(err) != codes.NotFound {
		rt.Logger.Error("failed default namespace read", "error", err)
		return err
	}

	// Default namespace not found, so create it
	nsData, err := anypb.New(&pbtenancy.Namespace{
		Description: fmt.Sprintf("default namespace for partition %s", res.Id.Name),
	})
	if err != nil {
		rt.Logger.Error("failed default namespace create", "error", err)
		return err
	}

	_, err = rt.Client.Write(ctx, &pbresource.WriteRequest{
		Resource: &pbresource.Resource{
			Id: &pbresource.ID{
				Name: resource.DefaultNamespaceName,
				Type: pbtenancy.NamespaceType,
				Tenancy: &pbresource.Tenancy{
					Partition: res.Id.Name,
					// TODO(spatel): Remove once peer tenancy sorted
					PeerName: resource.DefaultPeerName,
				},
			},
			Data: nsData,
		},
	})

	// Set status condition based on results of default namespace creation
	if err != nil {
		rt.Logger.Error("failed default namespace write", "error", err)
		condition = &pbresource.Condition{
			Type:    ConditionAccepted,
			State:   pbresource.Condition_STATE_FALSE,
			Reason:  EnsureDefaultNamespaceFailed,
			Message: err.Error(),
		}
	} else {
		rt.Logger.Info("created default namespace")
		condition = &pbresource.Condition{
			Type:   ConditionAccepted,
			State:  pbresource.Condition_STATE_TRUE,
			Reason: AcceptedOKReason,
		}
	}

	// Write status
	_, err = rt.Client.WriteStatus(ctx, &pbresource.WriteStatusRequest{
		Id:  res.Id,
		Key: StatusKey,
		Status: &pbresource.Status{
			ObservedGeneration: res.Generation,
			Conditions:         []*pbresource.Condition{condition},
		},
	})

	if err != nil {
		rt.Logger.Error("failed status write", "error", err)
		return err
	}
	return err
}

func ensureDeleted(ctx context.Context, rt controller.Runtime, res *pbresource.Resource) error {
	// TODO
	return nil
}
