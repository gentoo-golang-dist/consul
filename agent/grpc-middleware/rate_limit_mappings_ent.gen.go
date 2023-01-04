//go:build consulent
// +build consulent

//
package middleware

import "github.com/hashicorp/consul/agent/consul/rate"

func init() {
	rpcRateLimitSpecs["/partition.PartitionService/Delete"] = rate.OperationTypeWrite
	rpcRateLimitSpecs["/partition.PartitionService/List"] = rate.OperationTypeRead
	rpcRateLimitSpecs["/partition.PartitionService/Read"] = rate.OperationTypeRead
	rpcRateLimitSpecs["/partition.PartitionService/Write"] = rate.OperationTypeWrite
}
