//go:build consulent

package resource

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func blockBuiltinsDeletion(rtype *pbresource.Type, id *pbresource.ID) error {
	if err := blockDefaultPartitionDeletion(rtype, id); err != nil {
		return err
	}
	if err := blockDefaultNamespaceDeletion(rtype, id); err != nil {
		return err
	}
	return nil
}

func blockDefaultPartitionDeletion(rtype *pbresource.Type, id *pbresource.ID) error {
	if id.Name == resource.DefaultPartitionName && resource.EqualType(rtype, pbtenancy.PartitionType) {
		return status.Errorf(codes.InvalidArgument, "cannot delete default partition")
	}
	return nil
}
