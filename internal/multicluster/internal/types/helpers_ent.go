// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package types

import (
	"fmt"
	"github.com/hashicorp/consul/internal/resource"
	multiclusterv1alpha1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v1alpha1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/go-multierror"
)

func validateExportedServicesConsumer(consumer *multiclusterv1alpha1.ExportedServicesConsumer, merr error, indx int) error {
	switch consumer.GetConsumerTenancy().(type) {
	case *multiclusterv1alpha1.ExportedServicesConsumer_Peer:
		{
			if consumer.GetPeer() == "" || consumer.GetPeer() == "local" {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "peer",
					Index:   indx,
					Wrapped: fmt.Errorf("can not be empty or local"),
				})
			}
		}
	case *multiclusterv1alpha1.ExportedServicesConsumer_Partition:
		{
			if consumer.GetPartition() == "" {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "partition",
					Index:   indx,
					Wrapped: fmt.Errorf("can not be empty"),
				})
			}
		}
	case *multiclusterv1alpha1.ExportedServicesConsumer_SamenessGroup:
		{
			if consumer.GetSamenessGroup() == "" {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "sameness_group",
					Index:   indx,
					Wrapped: fmt.Errorf("can not be empty"),
				})
			}
		}
	}
	return merr
}

func ValidateComputedExportedServicesEnterprise(computedExportedServices *multiclusterv1alpha1.ComputedExportedServices) error {
	var merr error
	for indx, consumer := range computedExportedServices.GetConsumers() {
		for _, computedExportedServiceConsumer := range consumer.GetConsumers() {
			switch computedExportedServiceConsumer.GetConsumerTenancy().(type) {
			case *multiclusterv1alpha1.ComputedExportedServicesConsumer_Partition:
				if computedExportedServiceConsumer.GetPartition() == "" {
					merr = multierror.Append(merr, resource.ErrInvalidListElement{
						Name:    "partition",
						Index:   indx,
						Wrapped: fmt.Errorf("can not be empty"),
					})
				}
			case *multiclusterv1alpha1.ComputedExportedServicesConsumer_Peer:
				if computedExportedServiceConsumer.GetPeer() == "" {
					merr = multierror.Append(merr, resource.ErrInvalidListElement{
						Name:    "peer",
						Index:   indx,
						Wrapped: fmt.Errorf("can not be empty"),
					})
				}
			}
		}
	}

	return merr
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
