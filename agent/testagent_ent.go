//go:build consulent
// +build consulent

package agent

import (
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/proto/pbpeering"
)

func (a *TestAgent) RPCClientPartitions() pbpartition.PartitionServiceClient {
	return a.rpcClientPartitions
}

func (a *TestAgent) RPCClientPeering() pbpeering.PeeringServiceClient {
	return a.rpcClientPeering
}
