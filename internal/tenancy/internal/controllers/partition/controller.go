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
	StatusKey         = "consul.io/partition-controller"
	ConditionAccepted = "accepted"

	// Namespace releated reasons
	AcceptedOKReason = "Ok"

	// Failed to ensure default namespace exists/created
	EnsureDefaultNamespaceFailed = "EnsureDefaultNamespaceFailed"
)

func PartitionController() controller.Controller {
	return controller.ForType(pbtenancy.PartitionType).
		WithReconciler(&Reconciler{})
}

type Reconciler struct {
}

// Reconcile is responsible for reconciling partitions.
// - When a partition is creating, ensures that the default namespace in the partition is also created.
// - TODO: other deletion responsibilities
func (r *Reconciler) Reconcile(ctx context.Context, rt controller.Runtime, req controller.Request) error {
	rt.Logger = rt.Logger.With("resource", req.ID.Name, "controller", "partition")
	rt.Logger.Debug("reconciling...")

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
	var ap pbtenancy.Partition
	if err := res.Data.UnmarshalTo(&ap); err != nil {
		// This should never happen so just return an error for now instead
		// abandoning the reconciliation by returning nil for consistency
		// with other controllers.
		rt.Logger.Error("failed unmarshal", "error", err)
		return err
	}

	// TODO(spatel): "marked for deletion" path

	var condition *pbresource.Condition

	// Make sure "default" namespace in partition exists. If not, create it.
	_, err = rt.Client.Read(ctx, &pbresource.ReadRequest{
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
		rt.Logger.Trace("default namespace already exists")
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
	return err
}
