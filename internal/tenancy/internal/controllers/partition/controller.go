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
	"github.com/hashicorp/consul/internal/tenancy/internal/controllers/common"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

const (
	// StatusKey also serves as the finalizer name.
	StatusKey = "consul.io/partition-controller"

	// Some conditions and reasons are shared with namespaces. See
	// common.go for the full list.

	// Affiliated with common.ConditionAccepted
	ReasonEnsureDefaultNamespaceFailed = "EnsureDefaultNamespaceFailed"
)

func Controller(registry resource.Registry) *controller.Controller {
	return controller.NewController(StatusKey, pbtenancy.PartitionType).
		WithReconciler(&Reconciler{Registry: registry})
}

type Reconciler struct {
	Registry resource.Registry
}

// Reconcile is responsible for reconciling a partition resource.
//
// When a partition is created, ensures that a finalizer is added for cleanup
// and a default namespace is created.
//
// When a partition is marked for deletion, ensures that all tenants are deleted
// and finalizer is removed.
func (r *Reconciler) Reconcile(ctx context.Context, rt controller.Runtime, req controller.Request) error {
	rt.Logger = rt.Logger.With("resource", req.ID.Name, "controller", "partition")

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

	if err = common.EnsureHasFinalizer(ctx, rt, res, StatusKey); err != nil {
		return err
	}

	if err = ensureHasDefaultNamespace(ctx, rt, res); err != nil {
		return err
	}

	return nil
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

	reason := common.ReasonAcceptedOK
	if err != nil {
		reason = ReasonEnsureDefaultNamespaceFailed
	}
	return common.WriteStatus(ctx, rt, res, StatusKey, common.ConditionAccepted, reason, err)
}

func ensureDeleted(ctx context.Context, rt controller.Runtime, registry resource.Registry, res *pbresource.Resource) error {
	tenancy := &pbresource.Tenancy{
		Partition: res.Id.Name,
		PeerName:  resource.DefaultPeerName,
	}
	// Delete partition scoped tenants
	if err := common.EnsureTenantsDeleted(ctx, rt, registry, res, resource.ScopePartition, tenancy); err != nil {
		rt.Logger.Error("failed deleting tenants", "error", err)
		return common.WriteStatus(ctx, rt, res, StatusKey, common.ConditionDeleted, common.ReasonDeletionInProgress, err)
	}

	// Delete partition since all partition scoped tenants are deleted
	if err := common.EnsureResourceDeleted(ctx, rt, res, StatusKey); err != nil {
		rt.Logger.Error("failed deleting partition", "error", err)
		return err
	}
	return nil
}
