// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent

package tenancytest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	svctest "github.com/hashicorp/consul/agent/grpc-external/services/resource/testing"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

func TestReadNamespace_NotFound(t *testing.T) {
	cl := rtest.NewClient(svctest.NewResourceServiceBuilder().WithV2Tenancy(true).Run(t))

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
