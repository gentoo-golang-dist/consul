// +build consulent

package consul

import (
	"testing"

	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func TestInternal_InferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	setupEnterpriseCatalogData(t, codec, TestDefaultMasterToken, "dc1")

	fooToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	t.Run("node-dump", func(t *testing.T) {
		req := structs.DCSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var reply structs.IndexedNodeDump

		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.NodeDump", &req, &reply))

		nodes := reply.Dump
		require.Len(t, nodes, 2)

		nodeMap := make(map[string]*structs.NodeInfo)
		for _, node := range nodes {
			nodeMap[node.Node] = node
		}

		require.Contains(t, nodeMap, "test-node")
		require.Contains(t, nodeMap, srv.config.NodeName)

		// the test agents node doesn't have any services in
		// the foo namespace
		require.Empty(t, nodeMap[srv.config.NodeName].Services)

		// foo/web, foo/api, foo/api-sidecar-proxy
		require.Len(t, nodeMap["test-node"].Services, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range nodeMap["test-node"].Services {
			actual = append(actual, svc.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})

	t.Run("node-info", func(t *testing.T) {
		req := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			Node:         "test-node",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var reply structs.IndexedNodeDump
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.NodeInfo", &req, &reply))

		nodes := reply.Dump
		require.Len(t, nodes, 1)

		testNode := nodes[0]
		require.Equal(t, "test-node", testNode.Node)

		// foo/web, foo/api, foo/api-sidecar-proxy
		require.Len(t, testNode.Services, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range testNode.Services {
			actual = append(actual, svc.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})

	t.Run("service-dump", func(t *testing.T) {
		req := structs.ServiceDumpRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var reply structs.IndexedCheckServiceNodes
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.ServiceDump", &req, &reply))

		// inserted node and the test agent
		require.Len(t, reply.Nodes, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, csn := range reply.Nodes {
			actual = append(actual, csn.Service.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})
}

func TestInternal_ExportingPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	maybeSkipEntTest(t)

	s := newEntACLEndpointServerInPartition(t, "ap1")
	waitForLeaderEstablishment(t, s.srv)

	policy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Rules = `service "api" { policy = "write" }`
		policy.Partition = "ap1"
	})
	require.NoError(t, err)

	token, err := upsertTestToken(s.codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Policies = []structs.ACLTokenPolicyLink{{ID: policy.ID}}
		token.Partition = "ap1"
	})
	require.NoError(t, err)

	t.Run("no name", func(t *testing.T) {
		req := structs.ServiceSpecificRequest{
			// ServiceName:    "api",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "ap1"},
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}

		var reply structs.IndexedPartitionNames
		err := msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.Error(t, err)
	})

	t.Run("no partition", func(t *testing.T) {
		req := structs.ServiceSpecificRequest{
			ServiceName: "api",
			// EnterpriseMeta: structs.EnterpriseMeta{Partition: "ap1"},
			QueryOptions: structs.QueryOptions{Token: token.SecretID},
		}

		var reply structs.IndexedPartitionNames
		err := msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.Error(t, err)
	})

	t.Run("unauthenticated", func(t *testing.T) {
		req := structs.ServiceSpecificRequest{
			ServiceName:    "api",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "ap1"},
			// QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}

		var reply structs.IndexedPartitionNames
		err = msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.True(t, acl.IsErrPermissionDenied(err))
	})

	t.Run("invalid token", func(t *testing.T) {
		defaultPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
			policy.Rules = `service "api" { policy = "write" }`
			policy.Partition = "default" // Different partition
		})
		require.NoError(t, err)

		defaultToken, err := upsertTestToken(s.codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
			token.Policies = []structs.ACLTokenPolicyLink{{ID: defaultPolicy.ID}}
			token.Partition = "default" // Different partition
		})
		require.NoError(t, err)

		req := structs.ServiceSpecificRequest{
			ServiceName:    "api",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "ap1"},
			QueryOptions:   structs.QueryOptions{Token: defaultToken.SecretID},
		}

		var reply structs.IndexedPartitionNames
		err = msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.True(t, acl.IsErrPermissionDenied(err))
	})

	t.Run("partition exporting", func(t *testing.T) {
		// Setup:
		// - default partition exporting to ap1 and ap2 partitions
		// - ap1 partition exporting to default partition
		{
			req := pbpartition.PartitionWriteRequest{
				Partition: pbpartition.AdminPartition{Name: "ap2"},
			}
			respRaw, err := s.srv.raftApplyProtobuf(structs.PartitionWriteRequestType, &req)
			require.NoError(t, err)
			require.Nil(t, respRaw)

			entries := []*structs.PartitionExportsConfigEntry{
				{
					Name: "ap2",
					Services: []structs.ExportedService{
						{
							Name: "billing",
							Consumers: []structs.ServiceConsumer{
								{
									Partition: "ap1",
								},
							},
						},
					},
					EnterpriseMeta: structs.EnterpriseMeta{Namespace: "default", Partition: "ap2"},
				},
				{
					Name: "default",
					Services: []structs.ExportedService{
						{
							Name: "db",
							Consumers: []structs.ServiceConsumer{
								{
									Partition: "ap2",
								},
								{
									Partition: "ap1",
								},
							},
						},
						{
							Name: "cache",
							Consumers: []structs.ServiceConsumer{
								{
									Partition: "ap1",
								},
							},
						},
					},
					EnterpriseMeta: structs.EnterpriseMeta{Partition: "default"},
				},
			}

			for _, entry := range entries {
				req := structs.ConfigEntryRequest{
					Datacenter:   "dc1",
					Entry:        entry,
					WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
					Op:           structs.ConfigEntryUpsert,
				}
				_, err := s.srv.raftApply(structs.ConfigEntryRequestType, &req)
				require.NoError(t, err)
			}
		}

		req := structs.ServiceSpecificRequest{
			ServiceName:    "api",
			EnterpriseMeta: structs.EnterpriseMeta{Partition: "ap1"},
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}
		var reply structs.IndexedPartitionNames
		err := msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.NoError(t, err)

		expect := []string{"ap2", "default"}
		require.Equal(t, expect, reply.Partitions)
	})
}

func TestInternal_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	setupEnterpriseCatalogData(t, codec, TestDefaultMasterToken, "dc1")

	fooToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	t.Run("node-dump", func(t *testing.T) {
		req := structs.DCSpecificRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
			QueryOptions:   structs.QueryOptions{Token: fooToken.SecretID},
		}

		var reply structs.IndexedNodeDump

		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.NodeDump", &req, &reply))

		nodes := reply.Dump
		require.Len(t, nodes, 2)

		nodeMap := make(map[string]*structs.NodeInfo)
		for _, node := range nodes {
			nodeMap[node.Node] = node
		}

		require.Contains(t, nodeMap, "test-node")
		require.Contains(t, nodeMap, srv.config.NodeName)

		// the test agents node doesn't have any services in
		// the foo namespace and the services in other namespaces
		// will be filtered by ACLs
		require.Empty(t, nodeMap[srv.config.NodeName].Services)

		// foo/web, foo/api, foo/api-sidecar-proxy
		// the bar/web service is filtered by ACLs
		require.Len(t, nodeMap["test-node"].Services, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range nodeMap["test-node"].Services {
			actual = append(actual, svc.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})

	t.Run("node-info", func(t *testing.T) {
		req := structs.NodeSpecificRequest{
			Datacenter:     "dc1",
			Node:           "test-node",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
			QueryOptions:   structs.QueryOptions{Token: fooToken.SecretID},
		}

		var reply structs.IndexedNodeDump
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.NodeInfo", &req, &reply))

		nodes := reply.Dump
		require.Len(t, nodes, 1)

		testNode := nodes[0]
		require.Equal(t, "test-node", testNode.Node)

		// foo/web, foo/api, foo/api-sidecar-proxy
		// bar/web will be filtered by ACLs
		require.Len(t, testNode.Services, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range testNode.Services {
			actual = append(actual, svc.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})

	t.Run("service-dump", func(t *testing.T) {
		req := structs.ServiceDumpRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
			QueryOptions:   structs.QueryOptions{Token: fooToken.SecretID},
		}

		var reply structs.IndexedCheckServiceNodes
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.ServiceDump", &req, &reply))

		// 1 CheckServiceNode for each of the 3 services that exist in the foo namespace
		// the bar/web service will not exist in here and is filtered out due to ACLs
		require.Len(t, reply.Nodes, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, csn := range reply.Nodes {
			actual = append(actual, csn.Service.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})
}

func TestInferOIDCKind(t *testing.T) {
	t.Parallel()

	type testcase struct {
		// only one of these should be set
		discoveryURL string
		method       *structs.ACLAuthMethod

		expect string
	}

	cases := map[string]testcase{
		"wrong type": {
			method: &structs.ACLAuthMethod{Type: "kubernetes",
				Config: map[string]interface{}{
					"OIDCDiscoveryURL": "https://accounts.google.com/stuff",
				},
			},
		},
		"google": {
			discoveryURL: "https://accounts.google.com/stuff",
			expect:       "google",
		},
		"okta": {
			discoveryURL: "https://accounts.okta.com/stuff",
			expect:       "okta",
		},
		"auth0": {
			discoveryURL: "https://accounts.auth0.com/stuff",
			expect:       "auth0",
		},

		"microsoft": {
			discoveryURL: "https://accounts.microsoftonline.com/stuff",
			expect:       "microsoft",
		},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			require.False(t, tc.discoveryURL != "" && tc.method != nil, "sanity check")

			m := tc.method
			if m == nil {
				m = &structs.ACLAuthMethod{
					Type: "oidc",
					Config: map[string]interface{}{
						"OIDCDiscoveryURL": tc.discoveryURL,
					},
				}
			}

			got := inferOIDCKind(m)

			require.Equal(t, tc.expect, got)
		})
	}
}
