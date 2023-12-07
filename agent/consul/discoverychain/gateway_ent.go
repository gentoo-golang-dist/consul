//go:build consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package discoverychain

import (
	"fmt"
)

// entTargetNamespacePartition returns the formatted namespace and partition
// for targeting a specific upstream in the Enterprise version of Consul.
// This allows the gateway to disambiguate between upstreams with the same
// name in different namespaces and partitions.
func entTargetNamespacePartition(ns, pt string) string {
	return fmt.Sprintf("%s.%s.", ns, pt)
}
