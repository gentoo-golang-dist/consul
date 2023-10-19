// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package types

import (
	multiclusterv1alpha1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v1alpha1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

func ValidateExportedServicesEnterprise(exportedService *multiclusterv1alpha1.ExportedServices) error {
	// no op for ENT
	return nil
}

func ValidateNamespaceExportedServicesEnterprise(exportedService *multiclusterv1alpha1.NamespaceExportedServices) error {
	// no op for ENT
	return nil
}

func ValidatePartitionExportedServicesEnterprise(exportedService *multiclusterv1alpha1.PartitionExportedServices) error {
	// no op for ENT
	return nil
}

func ValidateComputedExportedServicesEnterprise(exportedService *multiclusterv1alpha1.ComputedExportedServices) error {
	// no op for ENT
	return nil
}
func MutateComputedExportedServices(res *pbresource.Resource) error {
	// no op for ENT
	return nil
}

func MutateExportedServices(res *pbresource.Resource) error {
	// no op for ENT
	return nil
}

func MutateNamespaceExportedServices(res *pbresource.Resource) error {
	// no op for ENT
	return nil
}

func MutatePartitionExportedServices(res *pbresource.Resource) error {
	// no op for ENT
	return nil
}
