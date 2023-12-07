// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package types

import (
	"fmt"

	"github.com/hashicorp/consul/internal/resource"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/go-multierror"
)

func validateExportedServicesConsumer(_ *pbmulticluster.ExportedServicesConsumer, _ int) error {
	return nil
}

func ValidateComputedExportedServicesEnterprise(computedExportedServices *pbmulticluster.ComputedExportedServices) error {
	var merr error
	for indx, consumer := range computedExportedServices.GetConsumers() {
		for _, computedExportedServiceConsumer := range consumer.GetConsumers() {
			switch computedExportedServiceConsumer.GetConsumerTenancy().(type) {
			case *pbmulticluster.ComputedExportedServicesConsumer_Partition:
				if computedExportedServiceConsumer.GetPartition() == "" {
					merr = multierror.Append(merr, resource.ErrInvalidListElement{
						Name:    "partition",
						Index:   indx,
						Wrapped: fmt.Errorf("can not be empty"),
					})
				}
			case *pbmulticluster.ComputedExportedServicesConsumer_Peer:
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

var ValidateSamenessGroup = resource.DecodeAndValidate(validateSamenessGroup)

func validateSamenessGroup(res *DecodedSamenessGroup) error {

	var merr error

	if len(res.Data.Members) == 0 {
		merr = multierror.Append(merr, resource.ErrInvalidField{
			Name:    "Members",
			Wrapped: fmt.Errorf("sameness groups must have at least one member"),
		})
		return merr
	}

	partition := res.Id.Tenancy.Partition
	includesLocal := false

	seenMembers := make(map[string]struct{})
	for indx, member := range res.Data.Members {
		var memberKey string
		switch member.GetMember().(type) {
		case *pbmulticluster.SamenessGroupMember_Partition:
			if member.GetPartition() == "" {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "partition",
					Index:   indx,
					Wrapped: fmt.Errorf("can not be empty"),
				})
			}

			if partition == member.GetPartition() {
				includesLocal = true
			}

			memberKey = fmt.Sprintf("partition_%s", member.GetPartition())
		case *pbmulticluster.SamenessGroupMember_Peer:
			if member.GetPeer() == "" {
				merr = multierror.Append(merr, resource.ErrInvalidListElement{
					Name:    "peer",
					Index:   indx,
					Wrapped: fmt.Errorf("can not be empty"),
				})
			}

			memberKey = fmt.Sprintf("peer_%s", member.GetPeer())
		}

		if _, ok := seenMembers[memberKey]; ok {
			merr = multierror.Append(merr, resource.ErrInvalidListElement{
				Name:    "members",
				Index:   indx,
				Wrapped: fmt.Errorf("sameness group members must be unique"),
			})
		}
		seenMembers[memberKey] = struct{}{}
	}

	if !includesLocal {
		merr = multierror.Append(merr, resource.ErrInvalidListElement{
			Name:    "partition",
			Wrapped: fmt.Errorf("the local partition must be a member of sameness groups"),
		})
	}

	return merr
}
