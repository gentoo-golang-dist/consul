//go:build consulent
// +build consulent

package gateways

func generateNamespaceName() string {
	return randomName("ns", 16)
}

func generatePartitionName() string {
	return randomName("part", 16)
}
