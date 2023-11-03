// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package tenancytest

import (
	"context"
	"testing"

	"github.com/hashicorp/consul/agent/grpc-external/services/resource"
	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	"github.com/hashicorp/consul/internal/tenancy"

	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/stretchr/testify/require"
)

func TestReadNamespace_NotFound(t *testing.T) {
	v2TenancyBridge := tenancy.NewV2TenancyBridge()
	config := resource.Config{TenancyBridge: v2TenancyBridge, UseV2Tenancy: true}
	client := svctest.RunResourceServiceWithConfig(t, config, tenancy.RegisterTypes)
	cl := rtest.NewClient(client)

	// create partition ap1
	rtest.Resource(pbtenancy.PartitionType, "ap1").
		WithData(t, validPartition()).Write(t, cl)

	// create namespace ns1 in ap1
	rtest.Resource(pbtenancy.NamespaceType, "ns1").
		WithTenancy(&pbresource.Tenancy{
			Partition: "ap1",
		}).
		WithData(t, validNamespace()).
		Write(t, cl)

	// create partition ap2
	rtest.Resource(pbtenancy.PartitionType, "ap2").
		WithData(t, validPartition()).Write(t, cl)

	// read namespace in wrong partition
	readNamespace := rtest.Resource(pbtenancy.NamespaceType, "ns1").
		WithTenancy(&pbresource.Tenancy{
			Partition: "ap2",
		}).
		WithData(t, validNamespace()).Build()

	_, err := cl.Read(context.Background(), &pbresource.ReadRequest{Id: readNamespace.Id})
	require.Error(t, err)
	require.Equal(t, codes.NotFound.String(), status.Code(err).String())
	require.Contains(t, err.Error(), "resource not found")
}
