//go:build consulent

package decode

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func init() {
	requestTypeZeroValues[structs.NamespaceWriteRequestType] = func() any { return new(pbnamespace.Namespace) }
	requestTypeZeroValues[structs.PartitionWriteRequestType] = func() any { return new(pbpartition.Partition) }
	requestTypeZeroValues[structs.NamespaceDeletionStatusRequestType] = func() any { return new(pbnamespace.NamespaceDeletionStatus) }
	requestTypeZeroValues[structs.AreaRequestType] = func() any { return new(structs.Area) }
}
