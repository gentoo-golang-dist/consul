//go:build consulent
// +build consulent

package types

import (
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v1alpha1"
)

const (
	PartitionKind = "Partition"
)

var (
	PartitionV1Alpha1Type = &pbresource.Type{
		Group:        GroupName,
		GroupVersion: VersionV1Alpha1,
		Kind:         PartitionKind,
	}

	PartitionType = PartitionV1Alpha1Type
)

func RegisterPartition(r resource.Registry) {
	r.Register(resource.Registration{
		Type:  PartitionV1Alpha1Type,
		Proto: &pbtenancy.Partition{},
		Scope: resource.ScopeCluster,
		// Mutate:   TODO
		// Validate: TODO
		// ACLs:     TODO
	})
}
