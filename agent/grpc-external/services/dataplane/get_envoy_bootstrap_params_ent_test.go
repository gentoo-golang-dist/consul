//go:build consulent
// +build consulent

package dataplane

import (
	"context"
	"testing"

	"github.com/hashicorp/go-hclog"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	acl "github.com/hashicorp/consul/acl"
	external "github.com/hashicorp/consul/agent/grpc-external"
	"github.com/hashicorp/consul/agent/grpc-external/testutils"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto-public/pbdataplane"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

const (
	partition = "admin1"
	namespace = "ns1"
)

func TestGetEnvoyBootstrapParamsEnt_Success(t *testing.T) {

	store := testutils.TestStateStore(t, nil)
	require.NoError(t, store.PartitionWrite(2, &pbpartition.Partition{Name: partition}))
	require.NoError(t, store.NamespaceWrite(2, &pbnamespace.Namespace{Name: namespace, Partition: partition}, true))

	registerReq := testRegisterRequestProxy(t)
	registerReq.Service.EnterpriseMeta.Partition = partition
	registerReq.Service.EnterpriseMeta.Namespace = namespace
	registerReq.EnterpriseMeta.Partition = partition
	registerReq.EnterpriseMeta.Namespace = namespace
	err := store.EnsureRegistration(1, registerReq)
	require.NoError(t, err)

	aclResolver := &MockACLResolver{}
	var authzContext acl.AuthorizerContext
	entMeta := acl.NewEnterpriseMetaWithPartition(partition, namespace)
	aclResolver.On("ResolveTokenAndDefaultMeta", testToken, &entMeta, &authzContext).
		Run(func(args mock.Arguments) {
			authz := args[2].(*acl.AuthorizerContext)
			authz.Partition = partition
			authz.Namespace = namespace
		}).
		Return(testutils.TestAuthorizerServiceReadEnt(t, partition, namespace, registerReq.Service.ID), nil)
	options := structs.QueryOptions{Token: testToken}
	ctx, err := external.ContextWithQueryOptions(context.Background(), options)
	require.NoError(t, err)

	server := NewServer(Config{
		GetStore:    func() StateStore { return store },
		Logger:      hclog.NewNullLogger(),
		ACLResolver: aclResolver,
		Datacenter:  serverDC,
	})
	client := testClient(t, server)

	req := &pbdataplane.GetEnvoyBootstrapParamsRequest{
		ServiceId: registerReq.Service.ID,
		NodeSpec:  &pbdataplane.GetEnvoyBootstrapParamsRequest_NodeName{NodeName: registerReq.Node},
		Partition: partition,
		Namespace: namespace,
	}
	resp, err := client.GetEnvoyBootstrapParams(ctx, req)
	require.NoError(t, err)

	require.Equal(t, registerReq.Service.Proxy.DestinationServiceName, resp.Service)
	require.Equal(t, serverDC, resp.Datacenter)
	require.Equal(t, registerReq.EnterpriseMeta.PartitionOrDefault(), resp.Partition)
	require.Equal(t, registerReq.EnterpriseMeta.NamespaceOrDefault(), resp.Namespace)
	require.Contains(t, resp.Config.Fields, proxyConfigKey)
	require.Equal(t, structpb.NewStringValue(proxyConfigValue), resp.Config.Fields[proxyConfigKey])
	require.Equal(t, convertToResponseServiceKind(registerReq.Service.Kind), resp.ServiceKind)
}

func TestGetEnvoyBootstrapParamsEnt_NotFoundError(t *testing.T) {
	type testCase struct {
		name            string
		req             *pbdataplane.GetEnvoyBootstrapParamsRequest
		expectedErrCode codes.Code
		expecteErrMsg   string
	}

	run := func(t *testing.T, tc testCase) {
		store := testutils.TestStateStore(t, nil)
		require.NoError(t, store.PartitionWrite(2, &pbpartition.Partition{Name: partition}))
		require.NoError(t, store.NamespaceWrite(2, &pbnamespace.Namespace{Name: namespace, Partition: partition}, true))

		registerReq := testRegisterRequestProxy(t)
		registerReq.Service.EnterpriseMeta.Partition = partition
		registerReq.Service.EnterpriseMeta.Namespace = namespace
		registerReq.EnterpriseMeta.Partition = partition
		registerReq.EnterpriseMeta.Namespace = namespace
		err := store.EnsureRegistration(1, registerReq)
		require.NoError(t, err)

		aclResolver := &MockACLResolver{}
		var authzContext acl.AuthorizerContext
		entMeta := acl.NewEnterpriseMetaWithPartition(tc.req.Partition, tc.req.Namespace)
		aclResolver.On("ResolveTokenAndDefaultMeta", testToken, &entMeta, &authzContext).
			Run(func(args mock.Arguments) {
				authz := args[2].(*acl.AuthorizerContext)
				authz.Partition = tc.req.Partition
				authz.Namespace = tc.req.Namespace
			}).
			Return(testutils.TestAuthorizerServiceReadEnt(t, partition, namespace, registerReq.Service.ID), nil)
		options := structs.QueryOptions{Token: testToken}
		ctx, err := external.ContextWithQueryOptions(context.Background(), options)
		require.NoError(t, err)

		server := NewServer(Config{
			GetStore:    func() StateStore { return store },
			Logger:      hclog.NewNullLogger(),
			ACLResolver: aclResolver,
		})
		client := testClient(t, server)

		resp, err := client.GetEnvoyBootstrapParams(ctx, tc.req)
		require.Nil(t, resp)
		require.Error(t, err)
		errStatus, ok := status.FromError(err)
		require.True(t, ok)
		require.Equal(t, tc.expectedErrCode.String(), errStatus.Code().String())
		require.Equal(t, tc.expecteErrMsg, errStatus.Message())
	}

	testCases := []testCase{
		{
			name: "lookup-service-by-wrong-partition",
			req: &pbdataplane.GetEnvoyBootstrapParamsRequest{
				ServiceId: proxyServiceID,
				NodeSpec:  &pbdataplane.GetEnvoyBootstrapParamsRequest_NodeName{NodeName: nodeName},
				Partition: partition + "invalid",
			},
			expectedErrCode: codes.NotFound,
			expecteErrMsg:   "node not found",
		},
		{
			name: "lookup-service-by-wrong-namespace",
			req: &pbdataplane.GetEnvoyBootstrapParamsRequest{
				ServiceId: proxyServiceID,
				NodeSpec:  &pbdataplane.GetEnvoyBootstrapParamsRequest_NodeName{NodeName: nodeName},
				Partition: partition,
				Namespace: namespace + "invalid",
			},
			expectedErrCode: codes.NotFound,
			expecteErrMsg:   "Service not found",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}

}
