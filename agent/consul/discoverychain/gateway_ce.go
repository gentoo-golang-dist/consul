//go:build !consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package discoverychain

// entTargetNamespacePartition returns the formatted namespace and partition
// for targeting a specific upstream in the Enterprise version of Consul.
// Its behavior is non-enterprise environments is to return an empty string.
func entTargetNamespacePartition(ns, pt string) string {
	// This should ease the transition of namespaces into CE.
	/* TODO (t-eckert) We will want to use something like this when namespaces come to CE.
	if ns != "" {
		return fmt.Sprintf("%s.", ns)
	}
	*/

	return ""
}
