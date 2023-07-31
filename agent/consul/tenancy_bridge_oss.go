// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build !consulent
// +build !consulent

package consul

import (
	"github.com/hashicorp/consul/acl"
)

func (b *V1TenancyBridge) NamespaceExists(partition, namespace string) (bool, error) {
	if partition == acl.DefaultPartitionName && namespace == acl.DefaultNamespaceName {
		return true, nil
	}
	return false, nil
}

func (b *V1TenancyBridge) PartitionExists(partition string) (bool, error) {
	if partition == acl.DefaultPartitionName {
		return true, nil
	}
	return false, nil
}
