//go:build consulent

package types

import (
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

const (
	PartitionKind = "Partition"
)

var (
	PartitionV2Beta1Type = &pbresource.Type{
		Group:        GroupName,
		GroupVersion: VersionV2Beta1,
		Kind:         PartitionKind,
	}

	PartitionType = PartitionV2Beta1Type
)

func RegisterPartition(r resource.Registry) {
	r.Register(resource.Registration{
		Type:  PartitionType,
		Proto: &pbtenancy.Partition{},
		Scope: resource.ScopeCluster,
		// Mutate:   TODO
		// Validate: TODO
		// ACLs:     TODO
	})
}
