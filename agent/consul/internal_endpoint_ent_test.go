//go:build consulent
// +build consulent

package consul

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

func TestInternal_InferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")

	fooToken, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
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
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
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
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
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
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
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

	policy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Rules = `service "api" { policy = "write" }`
		policy.Partition = "ap1"
	})
	require.NoError(t, err)

	token, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Policies = []structs.ACLTokenPolicyLink{{ID: policy.ID}}
		token.Partition = "ap1"
	})
	require.NoError(t, err)

	t.Run("no name", func(t *testing.T) {
		req := structs.ServiceSpecificRequest{
			ServiceName:    "",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}

		var reply structs.IndexedPartitionNames
		err := msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.Error(t, err)
	})

	t.Run("no partition", func(t *testing.T) {
		req := structs.ServiceSpecificRequest{
			ServiceName:    "api",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: ""},
			QueryOptions:   structs.QueryOptions{Token: token.SecretID},
		}

		var reply structs.IndexedPartitionNames
		err := msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.Error(t, err)
	})

	t.Run("unauthenticated", func(t *testing.T) {
		req := structs.ServiceSpecificRequest{
			ServiceName:    "api",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
			QueryOptions:   structs.QueryOptions{Token: ""},
		}

		var reply structs.IndexedPartitionNames
		err = msgpackrpc.CallWithCodec(s.codec, "Internal.ExportingPartitions", &req, &reply)
		require.True(t, acl.IsErrPermissionDenied(err))
	})

	t.Run("invalid token", func(t *testing.T) {
		defaultPolicy, err := upsertTestCustomizedPolicy(s.codec, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
			policy.Rules = `service "api" { policy = "write" }`
			policy.Partition = "default" // Different partition
		})
		require.NoError(t, err)

		defaultToken, err := upsertTestToken(s.codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
			token.Policies = []structs.ACLTokenPolicyLink{{ID: defaultPolicy.ID}}
			token.Partition = "default" // Different partition
		})
		require.NoError(t, err)

		req := structs.ServiceSpecificRequest{
			ServiceName:    "api",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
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
				Partition: &pbpartition.Partition{Name: "ap2"},
			}
			respRaw, err := s.srv.raftApplyProtobuf(structs.PartitionWriteRequestType, &req)
			require.NoError(t, err)
			require.Nil(t, respRaw)

			entries := []*structs.ExportedServicesConfigEntry{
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
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default", Partition: "ap2"},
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
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "default"},
				},
			}

			for _, entry := range entries {
				req := structs.ConfigEntryRequest{
					Datacenter:   "dc1",
					Entry:        entry,
					WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
					Op:           structs.ConfigEntryUpsert,
				}
				_, err := s.srv.raftApply(structs.ConfigEntryRequestType, &req)
				require.NoError(t, err)
			}
		}

		req := structs.ServiceSpecificRequest{
			ServiceName:    "api",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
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

	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")

	fooToken, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	t.Run("node-dump", func(t *testing.T) {
		req := structs.DCSpecificRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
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
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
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
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "*"},
			QueryOptions:   structs.QueryOptions{Token: fooToken.SecretID},
		}

		var reply structs.IndexedCheckServiceNodes
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.ServiceDump", &req, &reply))

		// 1 CheckServiceNode for each of the 3 services that exist in the foo namespace
		// the bar/web service will not exist in here and is filtered out due to ACLs
		require.Len(t, reply.Nodes, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, csn := range reply.Nodes {
			actual = append(actual, csn.Service.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})
}

func TestInternal_ServiceDump_Enterprise_Peered(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	_, srv := testServerWithConfig(t)
	codec := rpcClient(t, srv)

	testrpc.WaitForLeader(t, srv.RPC, "dc1")

	// Insert partition ap1
	require.NoError(t, srv.fsm.State().PartitionWrite(1, &pbpartition.Partition{Name: "ap1"}))

	// Insert a peer in default partition
	require.NoError(t, srv.fsm.State().PeeringWrite(2, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name: "default-peer",
			ID:   testUUID(),
		}}))
	// Insert a peer in ap1 partition
	require.NoError(t, srv.fsm.State().PeeringWrite(3, &pbpeering.PeeringWriteRequest{
		Peering: &pbpeering.Peering{
			Name:      "ap1-peer",
			ID:        testUUID(),
			Partition: "ap1",
		}}))

	// Insert node and service data as if it came from default-peer
	require.NoError(t, srv.fsm.State().EnsureNode(4, &structs.Node{Node: "node", Address: "127.0.0.1", PeerName: "default-peer"}))
	require.NoError(t, srv.fsm.State().EnsureService(5, "node",
		&structs.NodeService{
			ID:       "web",
			Service:  "web",
			Address:  "127.0.0.1",
			Port:     5000,
			PeerName: "default-peer",
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "foo", // this is an external namespace
			},
		}))

	// Insert node and service data as if it came from ap1-peer
	require.NoError(t, srv.fsm.State().EnsureNode(6,
		&structs.Node{
			Node:      "node",
			Address:   "127.0.0.1",
			PeerName:  "ap1-peer",
			Partition: "ap1",
		}))
	require.NoError(t, srv.fsm.State().EnsureService(7, "node",
		&structs.NodeService{
			ID:       "db",
			Service:  "db",
			Address:  "127.0.0.1",
			Port:     5000,
			PeerName: "ap1-peer",
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "foo", // this is an external namespace
				Partition: "ap1", // peering stream replaces the external partition with the local one
			},
		}))

	t.Run("peered request with default namespace returns imported services in foo namespace", func(t *testing.T) {
		req := structs.ServiceDumpRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "default"},
			PeerName:       "default-peer",
		}
		var reply structs.IndexedNodesWithGateways
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.ServiceDump", &req, &reply))
		require.Len(t, reply.ImportedNodes, 1)
		require.Equal(t, "web", reply.ImportedNodes[0].Service.Service)
	})

	t.Run("peered request with foo namespace returns imported services in foo namespace", func(t *testing.T) {
		req := structs.ServiceDumpRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			PeerName:       "default-peer",
		}
		var reply structs.IndexedNodesWithGateways
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.ServiceDump", &req, &reply))
		require.Len(t, reply.ImportedNodes, 1)
		require.Equal(t, "web", reply.ImportedNodes[0].Service.Service)
	})

	t.Run("peered request with ap1 partition returns imported services from correct peer", func(t *testing.T) {
		req := structs.ServiceDumpRequest{
			Datacenter:     "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
			PeerName:       "ap1-peer",
		}
		var reply structs.IndexedNodesWithGateways
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.ServiceDump", &req, &reply))
		require.Len(t, reply.ImportedNodes, 1)
		require.Equal(t, "db", reply.ImportedNodes[0].Service.Service)
	})

	t.Run("non-peered request still returns imported services from correct peer", func(t *testing.T) {
		req := structs.ServiceDumpRequest{
			Datacenter: "dc1",
		}
		var reply structs.IndexedNodesWithGateways
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.ServiceDump", &req, &reply))
		require.Len(t, reply.ImportedNodes, 1)
		require.Equal(t, "web", reply.ImportedNodes[0].Service.Service)
		require.Len(t, reply.Nodes, 1)
		require.Equal(t, "consul", reply.Nodes[0].Service.Service)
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

func TestInternal_Enterprise_KeyringOperation_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	const key1 = "H1dfkSZOVnP/JUnaBfTzXg=="

	keyBytes1, err := base64.StdEncoding.DecodeString(key1)
	require.NoError(t, err)

	// Create a server with partition "part1" and segment "alpha"
	s1, codec := testCreateSingleSegmentServer(t, keyBytes1, true)

	t.Run("list keys with only a server", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation:  structs.KeyringList,
			Datacenter: "dc1",
		}, &out))

		// Two responses (local lan/wan pools) from single-node cluster
		require.True(t, len(out.Responses) > 0)
		_, ok := out.Responses[0].Keys[key1]
		require.True(t, ok)

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"partition=dc1/part1:1",   // s1
			"segment=dc1/alpha:1",     // s1
			"wan=dc1:1",
		}, stringifyKeyringResponses(out))
	})

	// Start one segmented client and one partition client.
	_, _ = testCreateEnterpriseKeyringClients(t, s1, keyBytes1, true)

	t.Run("list keys with some clients", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation: structs.KeyringList,
		}, &out))

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"partition=dc1/part1:2",   // s1,a2
			"segment=dc1/alpha:2",     // s1,a1
			"wan=dc1:1",
		}, stringifyKeyringResponses(out))
	})
}

func TestInternal_Enterprise_KeyringOperation_SegmentsAndWAN(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	const key1 = "H1dfkSZOVnP/JUnaBfTzXg=="

	keyBytes1, err := base64.StdEncoding.DecodeString(key1)
	require.NoError(t, err)

	// Create a server with segment "alpha"
	s1, codec := testCreateSingleSegmentServer(t, keyBytes1, false)

	t.Run("list keys with only a server", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation:  structs.KeyringList,
			Datacenter: "dc1",
		}, &out))

		// Two responses (local lan/wan pools) from single-node cluster
		require.True(t, len(out.Responses) > 0)
		_, ok := out.Responses[0].Keys[key1]
		require.True(t, ok)

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"segment=dc1/alpha:1",     // s1
			"wan=dc1:1",
		}, stringifyKeyringResponses(out))
	})

	// Start a second server in another datacenter to test cross-dc queries
	_, s2 := testServerWithConfig(t, func(c *Config) {
		c.SerfLANConfig.MemberlistConfig.SecretKey = keyBytes1
		c.SerfWANConfig.MemberlistConfig.SecretKey = keyBytes1
		c.Datacenter = "dc2"
	})

	// Try to join
	joinWAN(t, s2, s1)

	waitForLeaderEstablishment(t, s2)

	// Start one segmented client.
	_, _ = testCreateEnterpriseKeyringClients(t, s1, keyBytes1, false)

	t.Run("list keys with some clients", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation: structs.KeyringList,
		}, &out))

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"partition=dc2/default:1", // s2
			"segment=dc1/alpha:2",     // s1,a1
			"wan=dc1:2",
		}, stringifyKeyringResponses(out))
	})
}

func TestInternal_Enterprise_KeyringOperationList_LocalOnly_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	const key1 = "H1dfkSZOVnP/JUnaBfTzXg=="

	keyBytes1, err := base64.StdEncoding.DecodeString(key1)
	require.NoError(t, err)

	s1, codec := testCreateSingleSegmentServer(t, keyBytes1, true)

	// Start one segmented client and one partition client.
	_, _ = testCreateEnterpriseKeyringClients(t, s1, keyBytes1, true)

	testutil.RunStep(t, "try request with LocalOnly set to true", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation: structs.KeyringList,
			LocalOnly: true,
		}, &out))

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"partition=dc1/part1:2",   // s1,a2
			"segment=dc1/alpha:2",     // s1,a1
		}, stringifyKeyringResponses(out))
	})

	testutil.RunStep(t, "try same request again but with LocalOnly set to false", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation: structs.KeyringList,
			LocalOnly: false,
		}, &out))

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"partition=dc1/part1:2",   // s1,a2
			"segment=dc1/alpha:2",     // s1,a1
			"wan=dc1:1",
		}, stringifyKeyringResponses(out))
	})
}

func TestInternal_Enterprise_KeyringOperationList_LocalOnly_SegmentsAndWAN(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	const key1 = "H1dfkSZOVnP/JUnaBfTzXg=="

	keyBytes1, err := base64.StdEncoding.DecodeString(key1)
	require.NoError(t, err)

	s1, codec := testCreateSingleSegmentServer(t, keyBytes1, false)

	// Start one segmented client.
	_, _ = testCreateEnterpriseKeyringClients(t, s1, keyBytes1, false)

	// Start a second agent to test cross-dc queries
	_, s2 := testServerWithConfig(t, func(c *Config) {
		c.SerfLANConfig.MemberlistConfig.SecretKey = keyBytes1
		c.SerfWANConfig.MemberlistConfig.SecretKey = keyBytes1
		c.Datacenter = "dc2"
	})

	// Try to join
	joinWAN(t, s2, s1)

	testutil.RunStep(t, "try request with LocalOnly set to true", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation: structs.KeyringList,
			LocalOnly: true,
		}, &out))

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"segment=dc1/alpha:2",     // s1,a1
		}, stringifyKeyringResponses(out))
	})

	testutil.RunStep(t, "try same request again but with LocalOnly set to false", func(t *testing.T) {
		var out structs.KeyringResponses
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.KeyringOperation", &structs.KeyringRequest{
			Operation: structs.KeyringList,
			LocalOnly: false,
		}, &out))

		require.Equal(t, []string{
			"partition=dc1/default:1", // s1
			"partition=dc2/default:1", // s2
			"segment=dc1/alpha:2",     // s1,a1
			"wan=dc1:2",
		}, stringifyKeyringResponses(out))
	})
}

func testCreateSingleSegmentServer(t *testing.T, secretKeyBytes []byte, withPartition bool) (*Server, rpc.ClientCodec) {
	_, srv := testServerWithConfig(t, func(c *Config) {
		c.Build = "1.7.3" // Ensure we can use Operator.SegmentAddr capability
		c.SerfLANConfig.MemberlistConfig.SecretKey = secretKeyBytes
		c.SerfWANConfig.MemberlistConfig.SecretKey = secretKeyBytes

		seg := makeSegment("alpha", freeport.GetOne(t))
		seg.SerfConfig.MemberlistConfig.SecretKey = secretKeyBytes
		c.Segments = []NetworkSegment{seg}
	})

	codec := rpcClient(t, srv)

	waitForLeaderEstablishment(t, srv)

	// create a single partition
	if withPartition {
		partitionClient := testPartitionClient(t, srv)
		_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{Name: "part1"},
		})
		require.NoError(t, err)

		// Wait until it's ready.
		retry.Run(t, func(r *retry.R) {
			require.Len(r, srv.gossipPartitions.ListSerfPartitions(), 2)
		})
	}

	return srv, codec
}

func testCreateEnterpriseKeyringClients(t *testing.T, srv *Server, secretKeyBytes []byte, withPartition bool) (segClient, partClient *Client) {
	// Start one segmented client.
	dir_a1, a1 := testClientWithConfig(t, func(c *Config) {
		c.Segment = "alpha"
		c.SerfLANConfig.MemberlistConfig.SecretKey = secretKeyBytes
	})
	t.Cleanup(func() {
		a1.Shutdown()
		os.RemoveAll(dir_a1)
	})

	joinLAN(t, a1, srv)

	if !withPartition {
		return a1, nil
	}

	// Start one partitioned client.
	dir_a2, a2 := testClientWithConfig(t, func(c *Config) {
		c.AgentPartition = "part1"
		c.SerfLANConfig.MemberlistConfig.SecretKey = secretKeyBytes
	})
	t.Cleanup(func() {
		a2.Shutdown()
		os.RemoveAll(dir_a2)
	})

	joinLAN(t, a2, srv)

	return a1, a2
}

func stringifyKeyringResponses(kr structs.KeyringResponses) []string {
	var out []string
	for _, resp := range kr.Responses {
		if resp.WAN {
			out = append(out, fmt.Sprintf("wan=%s:%d", resp.Datacenter, resp.NumNodes))
		} else if resp.Segment != "" {
			out = append(out, fmt.Sprintf("segment=%s/%s:%d", resp.Datacenter, resp.Segment, resp.NumNodes))
		} else {
			out = append(out, fmt.Sprintf("partition=%s/%s:%d", resp.Datacenter, resp.PartitionOrDefault(), resp.NumNodes))
		}
	}
	sort.Strings(out)
	return out
}

func TestInternal_PeeredUpstreams_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	_, s1 := testServerWithConfig(t)
	codec := rpcClient(t, s1)

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Services
	//   api        partition: ap1,     local         namespace: default
	//   web        partition: ap1,     peer: peer-a, namespace: peer-a-ns
	//   web-proxy  partition: ap1,     peer: peer-a, namespace: peer-a-ns
	//   db         partition: default, peer: peer-b, namespace: default
	//   db-proxy   partition: default, peer: peer-b, namespace: default
	registerLocalAndRemoteServicesVIPEnabledPartitioned(t, s1.fsm.State())

	t.Run("default partition only returns peers in that partition", func(t *testing.T) {
		args := structs.PartitionSpecificRequest{
			Datacenter: "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "ignored",
			},
		}
		var out structs.IndexedPeeredServiceList
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.PeeredUpstreams", &args, &out))
		expect := []structs.PeeredServiceName{
			{
				Peer:        "peer-b",
				ServiceName: structs.NewServiceName("db", acl.DefaultEnterpriseMeta()),
			},
		}
		require.Equal(t, expect, out.Services)
	})

	t.Run("non-default partition only returns peers in that partition", func(t *testing.T) {
		args := structs.PartitionSpecificRequest{
			Datacenter: "dc1",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "ap1",
				Namespace: "ignored",
			},
		}
		var out structs.IndexedPeeredServiceList
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Internal.PeeredUpstreams", &args, &out))
		expect := []structs.PeeredServiceName{
			{
				Peer:        "peer-a",
				ServiceName: structs.NewServiceName("web", &acl.EnterpriseMeta{Partition: "ap1", Namespace: "peer-a-ns"}),
			},
		}
		require.Equal(t, expect, out.Services)
	})
}

func registerLocalAndRemoteServicesVIPEnabledPartitioned(t *testing.T, state *state.Store) {
	t.Helper()

	_, entry, err := state.SystemMetadataGet(nil, structs.SystemMetadataVirtualIPsEnabled)
	require.NoError(t, err)
	require.NotNil(t, entry)
	require.Equal(t, "true", entry.Value)

	// insert partition
	require.NoError(t, state.PartitionWrite(10, &pbpartition.Partition{Name: "ap1"}))
	ap1EntMeta := acl.EnterpriseMeta{
		Partition: "ap1",
	}

	// Register a local connect-native service
	{
		require.NoError(t, state.EnsureRegistration(11, &structs.RegisterRequest{
			Node:    "foo",
			Address: "127.0.0.1",
			Service: &structs.NodeService{
				Service: "api",
				Connect: structs.ServiceConnect{
					Native: true,
				},
			},
			EnterpriseMeta: ap1EntMeta,
		}))
		// Should be assigned VIP
		psn := structs.PeeredServiceName{ServiceName: structs.NewServiceName("api", &ap1EntMeta)}
		vip, err := state.VirtualIPForService(psn)
		require.NoError(t, err)
		require.Equal(t, "240.0.0.1", vip)
	}

	// Register an imported service and its proxy in partition "ap1"
	{
		require.NoError(t, state.EnsureRegistration(11, &structs.RegisterRequest{
			Node:           "bar",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindTypical,
				Service: "web",
				ID:      "web-1",
			},
			PeerName: "peer-a",
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "peer-a-ns", // remote namespace
				Partition: "ap1",       // local partition
			},
		}))
		require.NoError(t, state.EnsureRegistration(12, &structs.RegisterRequest{
			Node:    "bar",
			Address: "127.0.0.2",
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "web-proxy",
				Service: "web-proxy",
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "web",
				},
			},
			PeerName: "peer-a",
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "peer-a-ns", // remote namespace
				Partition: "ap1",       // local partition
			},
		}))
		// Should be assigned one VIP for the real service name
		psn := structs.PeeredServiceName{
			Peer: "peer-a",
			ServiceName: structs.NewServiceName("web",
				&acl.EnterpriseMeta{
					Namespace: "peer-a-ns",
					Partition: "ap1",
				}),
		}
		vip, err := state.VirtualIPForService(psn)
		require.NoError(t, err)
		require.Equal(t, "240.0.0.2", vip)
		// web-proxy should not have a VIP
		psn = structs.PeeredServiceName{
			Peer: "peer-a",
			ServiceName: structs.NewServiceName("web-proxy",
				&acl.EnterpriseMeta{
					Namespace: "peer-a-ns",
					Partition: "ap1",
				}),
		}
		vip, err = state.VirtualIPForService(psn)
		require.NoError(t, err)
		require.Empty(t, vip)
	}

	// Register an imported service and its proxy from peer-b in default partition
	{
		require.NoError(t, state.EnsureRegistration(11, &structs.RegisterRequest{
			Node:           "gir",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindTypical,
				Service: "db",
				ID:      "db-1",
			},
			PeerName: "peer-b",
		}))
		require.NoError(t, state.EnsureRegistration(12, &structs.RegisterRequest{
			Node:    "gir",
			Address: "127.0.0.3",
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindConnectProxy,
				ID:      "db-proxy",
				Service: "db-proxy",
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceName: "db",
				},
			},
			PeerName: "peer-b",
		}))
		// Should be assigned one VIP for the real service name
		psn := structs.PeeredServiceName{Peer: "peer-b", ServiceName: structs.NewServiceName("db", nil)}
		vip, err := state.VirtualIPForService(psn)
		require.NoError(t, err)
		require.Equal(t, "240.0.0.3", vip)
		// db-proxy should not have a VIP
		psn = structs.PeeredServiceName{Peer: "peer-b", ServiceName: structs.NewServiceName("db-proxy", nil)}
		vip, err = state.VirtualIPForService(psn)
		require.NoError(t, err)
		require.Empty(t, vip)
	}

}
