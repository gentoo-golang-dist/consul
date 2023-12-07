//go:build !consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package discoverychain

import "fmt"

// entTargetNamespacePartition returns the formatted namespace and partition
// for targeting a specific upstream in the Enterprise version of Consul.
// Its behavior is non-enterprise environments is to return an empty string.
func entTargetNamespacePartition(ns, pt string) string {
	// This should ease the transition of namespaces into CE.
	if ns != "" {
		return fmt.Sprintf("%s.", ns)
	}

	return ""
}
