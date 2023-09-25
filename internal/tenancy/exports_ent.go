//go:build consulent
// +build consulent

package tenancy

import (
	"github.com/hashicorp/consul/internal/tenancy/internal/types"
)

var (
	// Enterprise resource Kind Names.

	Partition = types.PartitionKind

	// Enterprise resource Types for the v1alpha1 version.

	PartitionV1Alpha1Type = types.PartitionV1Alpha1Type

	// Enterprise resource Types for the latest version.

	PartitionType = types.PartitionType
)
