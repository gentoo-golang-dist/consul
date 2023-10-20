//go:build consulent

package tenancy

import (
	"github.com/hashicorp/consul/internal/tenancy/internal/types"
)

var (
	// Enterprise resource Kind Names.

	Partition = types.PartitionKind

	// Enterprise resource Types for the v2beta1 version.

	PartitionV2Beta1Type = types.PartitionV2Beta1Type

	// Enterprise resource Types for the latest version.

	PartitionType = types.PartitionType
)
