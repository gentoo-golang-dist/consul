//go:build !consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package discoverychain

// entTargetNamespacePartition returns the formatted namespace and partition
// for targeting a specific upstream in the Enterprise version of Consul.
// Its behavior is non-enterprise environments is to return an empty string.
func entTargetNamespacePartition(ns, pt string) string {
	return ""
}
