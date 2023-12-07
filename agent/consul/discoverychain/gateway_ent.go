//go:build consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package discoverychain

import (
	"fmt"
)

// entTargetNamespace returns the formatted namespace
// for targeting a specific upstream in the Enterprise version of Consul.
// This allows the gateway to disambiguate between upstreams with the same
// name in different namespaces.
func entTargetNamespace(ns string) string {
	return fmt.Sprintf("%s.", ns)
}

// entTargetPartition returns the formatted partition
// for targeting a specific upstream in the Enterprise version of Consul.
// This allows the gateway to disambiguate between upstreams with the same
// name in different partitions.
func entTargetPartition(pt string) string {
	return fmt.Sprintf("%s.", pt)
}
