//go:build consulent
// +build consulent

package agent

import "github.com/hashicorp/consul/proto/pbpartition"

func (a *TestAgent) RPCClientPartitions() pbpartition.PartitionServiceClient {
	return a.rpcClientPartitions
}
