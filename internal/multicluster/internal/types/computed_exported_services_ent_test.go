// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent
// +build consulent

package types

import (
	"github.com/hashicorp/consul/internal/resource/resourcetest"
	multiclusterv1alpha1 "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestComputedExportedServicesValidations(t *testing.T) {
	type testcase struct {
		Resource *pbresource.Resource
	}
	run := func(t *testing.T, tc testcase) {
		err := ValidateComputedExportedServices(tc.Resource)
		require.NoError(t, err)
	}

	cases := map[string]testcase{
		"computed exported services with peer": {
			Resource: resourcetest.Resource(multiclusterv1alpha1.ComputedExportedServicesType, ComputedExportedServicesName).
				WithData(t, validComputedExportedServicesWithPeer("peer")).
				Build(),
		},
		"computed exported services with partition": {
			Resource: resourcetest.Resource(multiclusterv1alpha1.ComputedExportedServicesType, ComputedExportedServicesName).
				WithData(t, validComputedExportedServicesWithPartition("partition")).
				Build(),
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestComputedExportedServicesValidations_Error(t *testing.T) {
	type testcase struct {
		Resource    *pbresource.Resource
		expectError string
	}
	run := func(t *testing.T, tc testcase) {
		err := ValidateComputedExportedServices(tc.Resource)
		require.Error(t, err)
		testutil.RequireErrorContains(t, err, tc.expectError)
	}

	cases := map[string]testcase{
		"computed exported services with peer": {
			Resource: resourcetest.Resource(multiclusterv1alpha1.ComputedExportedServicesType, ComputedExportedServicesName).
				WithData(t, validComputedExportedServicesWithPeer("")).
				Build(),
			expectError: `invalid element at index 0 of list "peer": can not be empty`,
		},
		"computed exported services with partition": {
			Resource: resourcetest.Resource(multiclusterv1alpha1.ComputedExportedServicesType, ComputedExportedServicesName).
				WithData(t, validComputedExportedServicesWithPartition("")).
				Build(),
			expectError: `invalid element at index 0 of list "partition": can not be empty`,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
