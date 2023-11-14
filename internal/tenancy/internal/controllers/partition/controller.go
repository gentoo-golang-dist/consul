//go:build consulent

package partition

import (
	"context"
	"errors"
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
	// StatusKey also serves as the finalizer name.
	StatusKey = "consul.io/partition-controller"

	// ConditionAccepted indicates the partition has a partition finalizer
	// and contains a default namespace.
	ConditionAccepted                  = "accepted"
	ReasonAcceptedOK                   = "Ok"
	ReasonEnsureDefaultNamespaceFailed = "EnsureDefaultNamespaceFailed"
	ReasonEnsureHasFinalizerFailed     = "EnsureHasFinalizerFailed"

	// ConditionDeleted indicates that the partition's tenants have been
	// deleted. It never has a state other than false because the
	// resource no longer exists at that point.
	ConditionDeleted         = "deleted"
	ReasonDeletionInProgress = "DeletionInProgress"
)

var (
	ErrStillHasTenants = errors.New("still has tenants")
)

func Controller(registry resource.Registry) controller.Controller {
	return controller.ForType(pbtenancy.PartitionType).
		WithReconciler(&Reconciler{Registry: registry})
}

type Reconciler struct {
	Registry resource.Registry
}

// Reconcile is responsible for reconciling a partition resource.
//   - When a partition is created, ensure that is has a finalizer key for cleanup
//     and a default namespace for tenants to reside.
//   - When a parition is marked for deletion, ensure that all its tenants are deleted.
func (r *Reconciler) Reconcile(ctx context.Context, rt controller.Runtime, req controller.Request) error {
	rt.Logger = rt.Logger.With("resource", req.ID.Name, "controller", "partition")
	rt.Logger.Debug("\n\n\nreconciling")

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
		return ensureDeleted(ctx, rt, r.Registry, res)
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
		return writeStatus(ctx, rt, res, ConditionAccepted, ReasonEnsureHasFinalizerFailed, err)
	}
	rt.Logger.Trace("added finalizer")
	return err
}

func ensureHasDefaultNamespace(ctx context.Context, rt controller.Runtime, res *pbresource.Resource) error {
	// Make sure default namespace in partition exists. If not, create it.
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

	reason := ReasonAcceptedOK
	if err != nil {
		reason = ReasonEnsureDefaultNamespaceFailed
	}
	return writeStatus(ctx, rt, res, ConditionAccepted, reason, err)
}

func ensureDeleted(ctx context.Context, rt controller.Runtime, registry resource.Registry, res *pbresource.Resource) error {
	// Delete partition scoped tenants
	if err := ensureTenantsDeleted(ctx, rt, registry, res); err != nil {
		rt.Logger.Error("failed deleting tenants", "error", err)
		return writeStatus(ctx, rt, res, ConditionDeleted, ReasonDeletionInProgress, err)
	}

	// Delete partition since all partition scoped tenants are deleted
	if err := ensureResourceDeleted(ctx, rt, res); err != nil {
		rt.Logger.Error("failed deleting partition", "error", err)
		return writeStatus(ctx, rt, res, ConditionDeleted, ReasonDeletionInProgress, err)
	}
	return nil
}

func ensureTenantsDeleted(ctx context.Context, rt controller.Runtime, registry resource.Registry, res *pbresource.Resource) error {
	// Useful stats to keep track of on every sweep
	numExistingHasFinalizer := 0
	numExistingOwned := 0
	numImmediateDeletes := 0
	numDeferredDeletes := 0

	// List doesn't support querying across all types so iterate through each one.
	for _, reg := range registry.Types() {
		// Only delete partition scoped tenants. The namespace controller is responsible for
		// deleting namespace scoped tenants.
		if reg.Scope != resource.ScopePartition {
			continue
		}

		// Get all tenants of the current type.
		rsp, err := rt.Client.List(ctx, &pbresource.ListRequest{
			Type: reg.Type,
			// TODO: Fix when peername removed from tenancy
			Tenancy: &pbresource.Tenancy{Partition: res.Id.Name, PeerName: resource.DefaultPeerName},
		})
		if err != nil {
			return err
		}

		if len(rsp.Resources) > 0 {
			rt.Logger.Trace(fmt.Sprintf("found %d tenant %s", len(rsp.Resources), reg.Type.Kind))
		}

		// Delete each qualified tenant.
		for _, tenant := range rsp.Resources {
			// Owned resources will be deleted when the parent resource is deleted (tombstone reaper)
			// so just skip over them.
			if tenant.Owner != nil {
				numExistingOwned++
				continue
			}

			// Skip anything that is already marked for deletion and has finalizers
			// since deletion of those resource is out of our control.
			if resource.IsMarkedForDeletion(tenant) && resource.HasFinalizers(tenant) {
				numExistingHasFinalizer++
				continue
			}

			// Delete tenant with a blanket non-CAS delete since we don't care about the version that
			// is deleted. Since we don't know whether the delete was immediate or deferred due to the
			// presense of a finalizer, we can't assume that the tenant is really deleted.
			_, err = rt.Client.Delete(ctx, &pbresource.DeleteRequest{Id: tenant.Id, Version: ""})
			if err != nil {
				// Bail on the first sign of trouble and retry in future reconciles.
				return err
			}

			// Classify the just deleted tenant since we're not fully vacated if a deferred delete occurred.
			if resource.HasFinalizers(tenant) {
				rt.Logger.Trace(fmt.Sprintf("deferred delete of partition tenant %q", tenant.Id.Name))
				numDeferredDeletes++
			} else {
				rt.Logger.Trace(fmt.Sprintf("immediate delete of partition tenant %q", tenant.Id.Name))
				numImmediateDeletes++
			}
		}
	}

	// Force reconcile if we have any lingering tenants.
	if numExistingOwned+numExistingHasFinalizer+numDeferredDeletes > 0 {
		if numExistingOwned > 0 {
			rt.Logger.Debug(fmt.Sprintf("delete blocked on %d remaining owned tenants", numExistingOwned))
		}
		if numExistingHasFinalizer > 0 {
			rt.Logger.Debug(fmt.Sprintf("delete blocked on %d remaining tenants with finalizers", numExistingHasFinalizer))
		}
		if numDeferredDeletes > 0 {
			rt.Logger.Debug(fmt.Sprintf("delete blocked on %d tenants which were just marked for deletion", numDeferredDeletes))
		}
		return ErrStillHasTenants
	}

	// We should have zero tenants and be good to continue.
	rt.Logger.Debug("no tenants - green light the partition delete")
	return nil
}

func ensureResourceDeleted(ctx context.Context, rt controller.Runtime, res *pbresource.Resource) error {
	// Remove finalizer if present
	if resource.HasFinalizer(res, StatusKey) {
		resource.RemoveFinalizer(res, StatusKey)
		_, err := rt.Client.Write(ctx, &pbresource.WriteRequest{Resource: res})
		if err != nil {
			rt.Logger.Error("failed write to remove finalizer")
			return writeStatus(ctx, rt, res, ConditionDeleted, ReasonDeletionInProgress, err)
		}
		rt.Logger.Trace("removed finalizer")
	}

	// Finally, delete the partition.
	_, err := rt.Client.Delete(ctx, &pbresource.DeleteRequest{Id: res.Id})
	if err != nil {
		rt.Logger.Error("failed final delete", "error", err)
		return writeStatus(ctx, rt, res, ConditionDeleted, ReasonDeletionInProgress, err)
	}

	// Success
	rt.Logger.Trace("finally deleted")
	return nil
}

// writeStatus writes the partition status. The state and message are based on
// whether error is nil (state=TRUE, message="") or not (state=FALSE, message=error).
// The passed in error is always returned unless the call to client.WriteStatus
// itself fails.
func writeStatus(ctx context.Context, rt controller.Runtime, res *pbresource.Resource, condition string, reason string, err error) error {
	state := pbresource.Condition_STATE_TRUE
	message := ""
	if err != nil {
		state = pbresource.Condition_STATE_FALSE
		message = err.Error()
	}

	newStatus := &pbresource.Status{
		ObservedGeneration: res.Generation,
		Conditions: []*pbresource.Condition{{
			Type:    condition,
			State:   state,
			Reason:  reason,
			Message: message,
		}},
	}

	// Skip the write if the status hasn't changed to keep write amplificiation in check.
	if resource.EqualStatus(res.Status[StatusKey], newStatus, false) {
		return err
	}

	_, statusErr := rt.Client.WriteStatus(ctx, &pbresource.WriteStatusRequest{
		Id:     res.Id,
		Key:    StatusKey,
		Status: newStatus,
	})

	if statusErr != nil {
		rt.Logger.Error("failed writing status", "error", statusErr)
		return statusErr
	}
	rt.Logger.Trace("wrote status", "status", newStatus)
	return err
}
