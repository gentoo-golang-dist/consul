//go:build consulent

package types

import (
	"fmt"

	"google.golang.org/protobuf/types/known/anypb"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/go-multierror"

	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func RegisterPartition(r resource.Registry) {
	r.Register(resource.Registration{
		Type:           pbtenancy.PartitionType,
		Proto:          &pbtenancy.Partition{},
		Scope:          resource.ScopeCluster,
		Validate:       ValidatePartition,
		Mutate:         MutatePartition,
		LicenseFeature: license.FeatureAdminPartitions.String(),
		// ACLS: TODO: blocked on V2 ACLs from ZTS team.
	})
}

func ValidatePartition(res *pbresource.Resource) error {
	var ap pbtenancy.Partition

	if err := res.Data.UnmarshalTo(&ap); err != nil {
		return resource.NewErrDataParse(&ap, err)
	}

	var merr error

	if res.Owner != nil {
		merr = multierror.Append(merr, resource.ErrInvalidField{
			Name:    "owner",
			Wrapped: fmt.Errorf("partition cannot have an owner"),
		})
	}

	switch res.Id.Name {
	case resource.DefaultPartitionName:
		merr = multierror.Append(merr, resource.ErrInvalidField{
			Name:    "name",
			Wrapped: fmt.Errorf("default partition cannot be updated"),
		})
	case "system", "universal", "operator", "root":
		merr = multierror.Append(merr, resource.ErrInvalidField{
			Name:    "name",
			Wrapped: fmt.Errorf("partition name %q is reserved for future internal use", res.Id.Name),
		})
	}

	return merr
}

// MutatePartition sets the resource data if nil since description is optional.
func MutatePartition(res *pbresource.Resource) error {
	if res.Data != nil {
		return nil
	}
	data, err := anypb.New(&pbtenancy.Partition{})
	if err != nil {
		return err
	}
	res.Data = data
	return nil
}
