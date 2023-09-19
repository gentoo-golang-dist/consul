// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent
// +build consulent

package resource

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (v *V2TenancyBridge) PartitionExists(partition string) (bool, error) {
	return false, status.Error(codes.Unimplemented, "V2 tenancy is not yet implemented")
}

func (v *V2TenancyBridge) IsPartitionMarkedForDeletion(partition string) (bool, error) {
	return false, status.Error(codes.Unimplemented, "V2 tenancy is not yet implemented")
}

func (v *V2TenancyBridge) NamespaceExists(partition, namespace string) (bool, error) {
	return false, status.Error(codes.Unimplemented, "V2 tenancy is not yet implemented")
}

func (v *V2TenancyBridge) IsNamespaceMarkedForDeletion(partition, namespace string) (bool, error) {
	return false, status.Error(codes.Unimplemented, "V2 tenancy is not yet implemented")
}
