// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package types

import (
	"fmt"

	"github.com/hashicorp/go-multierror"

	"github.com/hashicorp/consul/internal/resource"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
)

func validateExportedServicesConsumer(_ *pbmulticluster.ExportedServicesConsumer, _ int) error {
	return nil
}

func ValidateComputedExportedServicesEnterprise(computedExportedServices *pbmulticluster.ComputedExportedServices) error {
	var merr error
	for indx, service := range computedExportedServices.GetServices() {
		for _, consumer := range service.GetConsumers() {
			switch consumer.GetTenancy().(type) {
			case *pbmulticluster.ComputedExportedServiceConsumer_Partition:
				if consumer.GetPartition() == "" {
					merr = multierror.Append(merr, resource.ErrInvalidListElement{
						Name:    "partition",
						Index:   indx,
						Wrapped: fmt.Errorf("can not be empty"),
					})
				}
			case *pbmulticluster.ComputedExportedServiceConsumer_Peer:
				if consumer.GetPeer() == "" {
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
