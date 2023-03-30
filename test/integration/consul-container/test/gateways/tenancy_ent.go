//go:build consulent
// +build consulent

package gateways

func getNamespace() string {
	return randomName("ns", 16)
}

func getPartition() string {
	return ""
}
