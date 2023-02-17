//go:build consulent
// +build consulent

package agent

import (
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeering"
)

func (a *TestAgent) RPCClientPartitions() pbpartition.PartitionServiceClient {
	return a.rpcClientPartitions
}

func (a *TestAgent) RPCClientPeering() pbpeering.PeeringServiceClient {
	return a.rpcClientPeering
}
