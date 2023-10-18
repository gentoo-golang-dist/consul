//go:build consulent

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package tenancy

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/resource/demo"
	"github.com/hashicorp/consul/proto-public/pbresource"

	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
)

// Non-default Namespace and Partition.
var nonDefaultTenancy = &pbresource.Tenancy{
	Namespace: "ns1",
	Partition: "ap1",
	PeerName:  "local",
}

// bootstrapACL is a helper function for configuring the required ACL policies needed to run a tenancy test.
// It returns a new token secret that can be used to authenticate API requests.
func bootstrapACL(t *testing.T, client *api.Client, bootstrapToken string) string {
	t.Helper()

	// Create read/write policy for resource with tenancy.
	_, _, err := client.ACL().PolicyCreate(&api.ACLPolicy{
		Name:      "tenancy-write-list-blah",
		Namespace: nonDefaultTenancy.Namespace,
		Partition: nonDefaultTenancy.Partition,
		Rules:     `key_prefix "resource/" { policy = "write" } key_prefix "resource/" { policy = "list" }`,
	}, &api.WriteOptions{
		Token:     bootstrapToken,
		Namespace: nonDefaultTenancy.Namespace,
		Partition: nonDefaultTenancy.Partition,
	})
	require.NoError(t, err)

	// Create an ACL token using the tenancy policy.
	token, _, err := client.ACL().TokenCreate(&api.ACLToken{
		Description: "agent token",
		Policies: []*api.ACLTokenPolicyLink{
			{
				Name: "tenancy-write-list-blah",
			},
		},
		Namespace: nonDefaultTenancy.Namespace,
		Partition: nonDefaultTenancy.Partition,
	}, &api.WriteOptions{
		Token:     bootstrapToken,
		Namespace: nonDefaultTenancy.Namespace,
		Partition: nonDefaultTenancy.Partition,
	})
	require.NoError(t, err)

	return token.SecretID
}

// TestTenancy is responsible for testing multiple usecases against a single server cluster
// with the "resource-apis" experiment and ACLs enabled.
// The following assertions are tested:
// 1. Creating a non-default namespace and partition does not error.
// 2. Create a resource in a non-default namespace and partition does not error.
// 3. Listing all resources in a non-default namespace and partition does not error.
// 4. Deleting a resource in a non-default namespace and partition does not error.
// 5. Using an incorrect ACL token on a non-default namespace and partition returns an error.
// 6. Writing a resource with an un-specified tenancy results in the resource inheriting tenancy from the ACL token.
func TestTenancy(t *testing.T) {
	t.Parallel()

	// Create a single node cluster with the "resource-apis" experiment and ACLs enabled.
	cluster, _, apiClient := libtopology.NewCluster(t, &libtopology.ClusterConfig{
		NumServers: 1,
		BuildOpts: &libcluster.BuildOptions{
			Datacenter: "dc1",
			ACLEnabled: true,
		},
		Cmd: `-hcl=experiments=["resource-apis"]`,
	})
	require.Len(t, cluster.Servers(), 1)

	// Create non-default namespace and partition.
	_, _, err := apiClient.Partitions().Create(context.Background(), &api.Partition{Name: nonDefaultTenancy.Partition}, nil)
	require.NoError(t, err)
	_, _, err = apiClient.Namespaces().Create(&api.Namespace{Name: nonDefaultTenancy.Namespace}, &api.WriteOptions{Partition: nonDefaultTenancy.Partition})
	require.NoError(t, err)

	// Create ACL token for the non-default namespace and partition.
	aclToken := bootstrapACL(t, apiClient, cluster.TokenBootstrap)

	// Construct a gRPC client with the ACL token embedded in metadata.
	conn := cluster.Servers()[0].GetGRPCConn()
	t.Cleanup(func() {
		require.NoError(t, conn.Close())
	})
	grpcClient := pbresource.NewResourceServiceClient(conn)
	md := metadata.Pairs("X-Consul-Token", aclToken)
	ctx := metadata.NewOutgoingContext(context.Background(), md)

	// Construct a new resource.
	artist, err := demo.GenerateV2Artist()
	require.NoError(t, err)
	artist.Id.Tenancy = nonDefaultTenancy

	// Attempt to write a resource in the "ns1" namespace and "pa1" partition.
	_, err = grpcClient.Write(ctx, &pbresource.WriteRequest{Resource: artist})
	require.NoError(t, err)
	require.Equal(t, codes.OK, status.Code(err))

	// Attempt to list resources in the "ns1" namespace and "pa1" partition.
	// Assert that we receive the expected demo artist.
	listReq := &pbresource.ListRequest{
		Type:    artist.Id.Type,
		Tenancy: nonDefaultTenancy,
	}
	listRes, err := grpcClient.List(ctx, listReq)
	require.NoError(t, err)
	require.Equal(t, codes.OK, status.Code(err))
	require.Len(t, listRes.Resources, 1)
	require.Equal(t, artist.Id.Name, listRes.Resources[0].Id.Name)

	// Attempt to delete the "api" resource in the "ns1" namespace and "pa1" partition.
	_, err = grpcClient.Delete(ctx, &pbresource.DeleteRequest{Id: artist.Id})
	require.NoError(t, err)
	require.Equal(t, codes.OK, status.Code(err))

	// Attempt to list resources in the default namespace and partition with a tenancy
	// scoped ACL token.
	listReq = &pbresource.ListRequest{
		Type:    artist.Id.Type,
		Tenancy: resource.DefaultNamespacedTenancy(),
	}
	_, err = grpcClient.List(ctx, listReq)
	require.Error(t, err)
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	// Verify tenancy inherited from token when not speficied.
	artist2, err := demo.GenerateV2Artist()
	require.NoError(t, err)
	artist2.Id.Tenancy.Namespace = ""
	artist2.Id.Tenancy.Partition = ""

	writeRes, err := grpcClient.Write(ctx, &pbresource.WriteRequest{Resource: artist2})
	require.NoError(t, err)
	require.Equal(t, codes.OK, status.Code(err))
	require.Equal(t, nonDefaultTenancy.Namespace, writeRes.Resource.Id.Tenancy.Namespace)
	require.Equal(t, nonDefaultTenancy.Partition, writeRes.Resource.Id.Tenancy.Partition)
}
