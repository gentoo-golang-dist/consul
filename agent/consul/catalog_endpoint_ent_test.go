//go:build consulent

package consul

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

// requirePermissionDeniedError is a helper routine for asserting that the given error interface
// was non-nil and that the error represents an acl.ErrPermissionDenied error
func requirePermissionDeniedError(t *testing.T, err error) {
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "Error is not a permission denied error: %v", err)
}

func upsertTestCoordinate(codec rpc.ClientCodec, secret, datacenter, name, partition string) error {
	req := structs.CoordinateUpdateRequest{
		Datacenter:     datacenter,
		Node:           name,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
		Coord:          generateRandomCoordinate(),
		WriteRequest:   structs.WriteRequest{Token: secret},
	}
	var out struct{}
	return msgpackrpc.CallWithCodec(codec, "Coordinate.Update", &req, &out)
}

// upsertTestNode is a helper for using the Catalog.Register RPC to register a new node.
func upsertTestNode(codec rpc.ClientCodec, secret, datacenter, name, partition string, modify func(*structs.RegisterRequest)) error {
	nodeID, err := lib.GenerateUUID(nil)
	if err != nil {
		return err
	}

	req := structs.RegisterRequest{
		Datacenter:     datacenter,
		ID:             types.NodeID(nodeID),
		Node:           name,
		Address:        "127.0.0.1",
		EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(partition),
		WriteRequest:   structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out struct{}
	return msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out)
}

// upsertTestService is a helper for using the Catalog.Register RPC to register a new service
func upsertTestService(codec rpc.ClientCodec, secret, datacenter, name, node, nodePartition string, modify func(*structs.NodeService)) error {
	req := structs.RegisterRequest{
		Datacenter:     datacenter,
		Node:           node,
		SkipNodeUpdate: true,
		Service: &structs.NodeService{
			ID:      name,
			Service: name,
			Port:    8080,
		},
		EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(nodePartition),
		WriteRequest:   structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(req.Service)
	}

	var out struct{}
	return msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out)
}

// upsertTestCheck is a helper for using the Catalog.Register RPC to register a new check
func upsertTestCheck(codec rpc.ClientCodec, secret, datacenter, name, node, nodePartition string, modify func(*structs.HealthCheck)) error {
	req := structs.RegisterRequest{
		Datacenter:     datacenter,
		Node:           node,
		SkipNodeUpdate: true,
		Check: &structs.HealthCheck{
			Node:    node,
			CheckID: types.CheckID(name),
			Name:    name,
			Status:  "passing",
			Type:    "ttl",
		},
		EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(nodePartition),
		WriteRequest:   structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(req.Check)
	}

	var out struct{}
	return msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out)
}

// catalogDeregister is a helper function to setup a request to the Catalog.Deregister endpoint and perform the
// RPC. With the defaults it will deregister a node.
func catalogDeregister(codec rpc.ClientCodec, secret, datacenter, node, partition string, modify func(*structs.DeregisterRequest)) error {
	req := structs.DeregisterRequest{
		Datacenter:     datacenter,
		Node:           node,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
		WriteRequest:   structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out struct{}
	return msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &req, &out)
}

// deleteTestNode is a helper to issue an RPC to Catalog.Deregister to deregister a node
func deleteTestNode(codec rpc.ClientCodec, secret, datacenter, node, partition string, modify func(*structs.DeregisterRequest)) error {
	return catalogDeregister(codec, secret, datacenter, node, partition, modify)
}

// deleteTestService is a helper to issue an RPC to Catalog.Deregister to deregister a service
func deleteTestService(codec rpc.ClientCodec, secret, datacenter, svc, node, partition string, modify func(*structs.DeregisterRequest)) error {
	return catalogDeregister(codec, secret, datacenter, node, partition, func(req *structs.DeregisterRequest) {
		req.ServiceID = svc
		if modify != nil {
			modify(req)
		}
	})
}

// deleteTestCheck is a helper to issue an RPC to Catalog.Deregister to deregister a check
func deleteTestCheck(codec rpc.ClientCodec, secret, datacenter string, check types.CheckID, node, partition string, modify func(*structs.DeregisterRequest)) error {
	return catalogDeregister(codec, secret, datacenter, node, partition, func(req *structs.DeregisterRequest) {
		req.CheckID = check
		if modify != nil {
			modify(req)
		}
	})
}

// catalogListServices is a helper function to invoke the Catalog.ListServices RPC
func catalogListServices(codec rpc.ClientCodec, secret, datacenter string, modify func(*structs.DCSpecificRequest)) (*structs.IndexedServices, error) {
	req := structs.DCSpecificRequest{
		Datacenter:   "dc1",
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedServices
	if err := msgpackrpc.CallWithCodec(codec, "Catalog.ListServices", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// catalogServiceList is a helper function to invoke the Catalog.ListServices RPC
func catalogServiceList(codec rpc.ClientCodec, secret, datacenter string, modify func(*structs.DCSpecificRequest)) (*structs.IndexedServiceList, error) {
	req := structs.DCSpecificRequest{
		Datacenter:   "dc1",
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedServiceList
	if err := msgpackrpc.CallWithCodec(codec, "Catalog.ServiceList", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// catalogServiceNodes is a helper function to invoke the Catalog.ServiceNodes RPC
func catalogServiceNodes(codec rpc.ClientCodec, secret, datacenter, service string, modify func(*structs.ServiceSpecificRequest)) (*structs.IndexedServiceNodes, error) {
	req := structs.ServiceSpecificRequest{
		Datacenter:   "dc1",
		ServiceName:  service,
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedServiceNodes
	if err := msgpackrpc.CallWithCodec(codec, "Catalog.ServiceNodes", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// catalogNodeServices is a helper function to invoke the Catalog.NodeServices RPC
func catalogNodeServices(codec rpc.ClientCodec, secret, datacenter, node string, modify func(*structs.NodeSpecificRequest)) (*structs.IndexedNodeServices, error) {
	req := structs.NodeSpecificRequest{
		Datacenter:   "dc1",
		Node:         node,
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedNodeServices
	if err := msgpackrpc.CallWithCodec(codec, "Catalog.NodeServices", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// catalogNodeServiceList is a helper function to invoke the Catalog.NodeServices RPC
func catalogNodeServiceList(codec rpc.ClientCodec, secret, datacenter, node string, modify func(*structs.NodeSpecificRequest)) (*structs.IndexedNodeServiceList, error) {
	req := structs.NodeSpecificRequest{
		Datacenter:   "dc1",
		Node:         node,
		QueryOptions: structs.QueryOptions{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out structs.IndexedNodeServiceList
	if err := msgpackrpc.CallWithCodec(codec, "Catalog.NodeServiceList", &req, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// setupEnterpriseCatalogData is used to prime a test agent with some basic namespaces and
// catalog data that can be used for other testing. The following resources will be created
// inside the given partition (partition must exist).
//
// Namespace "foo"
// Namespace "bar"
// Node "test-node"
// Service foo/web
// Service bar/web
// Service foo/api
// Service foo/api-sidecar-proxy
// Check foo/web-chk for service foo/web
// Check bar/web-chk for service bar/web
// Check foo/api-chk for service foo/api
// Check foo/api-proxy-chk for service foo/api-sidecar-proxy
func setupEnterpriseCatalogData(t *testing.T, codec rpc.ClientCodec, secret, dc, partition string) {
	t.Helper()

	if partition == "" {
		partition = "default"
	}

	assignFooNSToService := func(svc *structs.NodeService) {
		svc.EnterpriseMeta.Namespace = "foo"
	}
	assignBarNSToService := func(svc *structs.NodeService) {
		svc.EnterpriseMeta.Namespace = "bar"
	}
	assignFooNSToCheck := func(chk *structs.HealthCheck) {
		chk.EnterpriseMeta.Namespace = "foo"
	}
	assignBarNSToCheck := func(chk *structs.HealthCheck) {
		chk.EnterpriseMeta.Namespace = "bar"
	}

	// insert the test namespace
	_, err := upsertTestCustomizedNamespaceInPartition(codec, secret, dc, "foo", partition, nil)
	require.NoError(t, err)

	_, err = upsertTestCustomizedNamespaceInPartition(codec, secret, dc, "bar", partition, nil)
	require.NoError(t, err)

	require.NoError(t, upsertTestNode(codec, secret, dc, "test-node", partition, nil))
	require.NoError(t, upsertTestCheck(codec, secret, dc, "test-node-chk", "test-node", partition, nil))

	require.NoError(t, upsertTestService(codec, secret, dc, "web", "test-node", partition, assignFooNSToService))
	require.NoError(t, upsertTestService(codec, secret, dc, "web", "test-node", partition, assignBarNSToService))
	require.NoError(t, upsertTestService(codec, secret, dc, "api", "test-node", partition, assignFooNSToService))
	require.NoError(t, upsertTestService(codec, secret, dc, "api-sidecar-proxy", "test-node", partition, func(svc *structs.NodeService) {
		assignFooNSToService(svc)
		svc.Kind = structs.ServiceKindConnectProxy
		svc.Proxy.DestinationServiceName = "api"
		svc.Proxy.DestinationServiceID = "api"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "web-chk", "test-node", partition, func(hc *structs.HealthCheck) {
		assignFooNSToCheck(hc)
		hc.ServiceName = "web"
		hc.ServiceID = "web"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "web-chk", "test-node", partition, func(hc *structs.HealthCheck) {
		assignBarNSToCheck(hc)
		hc.ServiceName = "web"
		hc.ServiceID = "web"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "api-chk", "test-node", partition, func(hc *structs.HealthCheck) {
		assignFooNSToCheck(hc)
		hc.ServiceName = "api"
		hc.ServiceID = "api"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "api-proxy-chk", "test-node", partition, func(hc *structs.HealthCheck) {
		assignFooNSToCheck(hc)
		hc.ServiceName = "api-sidecar-proxy"
		hc.ServiceID = "api-sidecar-proxy"
	}))
}

func TestCatalog_Enterprise_InferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	initialManagementToken := "4c24fa41-31e6-4088-b93e-4d4b0049e005"

	dir, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = initialManagementToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})

	defer os.RemoveAll(dir)
	defer srv.Shutdown()

	codec := rpcClient(t, srv)

	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1")
	waitForLeaderEstablishment(t, srv)

	_, err := upsertTestCustomizedNamespace(codec, initialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooToken, err := upsertTestToken(codec, initialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	nodeName := uniqueNodeName(t.Name())
	nodeID := types.NodeID("9134c3bc-fffa-409a-a29f-09528ceb8220")

	// register a node with the initial management token
	nodeRegistration := structs.RegisterRequest{
		Datacenter:   "dc1",
		ID:           nodeID,
		Node:         nodeName,
		Address:      "127.0.0.1",
		WriteRequest: structs.WriteRequest{Token: initialManagementToken},
	}
	var out struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &nodeRegistration, &out))

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	svcRegistered := t.Run("Register", func(t *testing.T) {
		request := structs.RegisterRequest{
			Datacenter:     "dc1",
			ID:             nodeID,
			Node:           nodeName,
			Address:        "127.0.0.1",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Service: "db",
				Port:    8000,
			},
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
		}

		var out struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &request, &out))

		_, services, err := srv.fsm.State().ServiceNodes(nil, "db", &fooMeta, "")
		require.NoError(t, err)
		require.Len(t, services, 1)
		require.Equal(t, "foo", services[0].Namespace)
	})

	t.Run("ListServices", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.DCSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var out structs.IndexedServices
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.ListServices", &request, &out))
		require.Len(t, out.Services, 1, "Services: %+v", out.Services)
		require.Contains(t, out.Services, "db")
		require.Equal(t, "foo", out.EnterpriseMeta.Namespace)
	})

	t.Run("ServiceNodes", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.ServiceSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			ServiceName:  "db",
		}

		var out structs.IndexedServiceNodes
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.ServiceNodes", &request, &out))
		require.Len(t, out.ServiceNodes, 1)
		require.Equal(t, "foo", out.ServiceNodes[0].Namespace)
	})

	t.Run("NodeServices", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Node:         nodeName,
		}

		var out structs.IndexedNodeServices
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.NodeServices", &request, &out))
		require.NotNil(t, out.NodeServices)
		require.Len(t, out.NodeServices.Services, 1)
		require.Contains(t, out.NodeServices.Services, "db")
		require.Equal(t, "foo", out.NodeServices.Services["db"].Namespace)
	})

	t.Run("NodeServiceList", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Node:         nodeName,
		}

		var out structs.IndexedNodeServiceList
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.NodeServiceList", &request, &out))
		require.NotNil(t, out.NodeServices)
		require.Len(t, out.NodeServices.Services, 1)
		require.Equal(t, "foo", out.NodeServices.Services[0].Namespace)
	})

	t.Run("Deregister", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "Register subtest failed")
		}

		request := structs.DeregisterRequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
			Node:         nodeName,
			ServiceID:    "db",
		}

		var out struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &request, &out))

		_, services, err := srv.fsm.State().ServiceNodes(nil, "db", &fooMeta, "")
		require.NoError(t, err)
		require.Len(t, services, 0)
	})
}

func TestCatalog_Register_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert partitions east and west
	insertTestPartitions(t, srv)

	// setup data inside every partition
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "east")

	tokenCache := map[string]string{}
	makeToken := func(t *testing.T, policy string) string {
		t.Helper()
		if cached, ok := tokenCache[policy]; ok {
			return cached
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		tokenCache[policy] = token.SecretID
		return token.SecretID
	}

	// END SETUP

	// Node-level ACLs
	{
		type testcase struct {
			name          string
			nodePartition string
			token         string
			deny          bool
		}
		run := func(t *testing.T, tc testcase) {
			partition := "default"
			if tc.nodePartition != "" {
				partition = tc.nodePartition
			}

			// Try inserting a node
			{
				nodeID, err := lib.GenerateUUID(nil)
				require.NoError(t, err)

				req := structs.RegisterRequest{
					Datacenter:     "dc1",
					ID:             types.NodeID(nodeID),
					Node:           "test-node",
					Address:        "127.0.0.1",
					EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(partition),
					WriteRequest:   structs.WriteRequest{Token: tc.token},
				}

				var out struct{}
				err = msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out)

				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}

			// Try inserting a node-level check
			{
				req := structs.RegisterRequest{
					Datacenter:     "dc1",
					Node:           "test-node",
					SkipNodeUpdate: true,
					Check: &structs.HealthCheck{
						Node:    "test-node",
						CheckID: types.CheckID("test-chk"),
						Name:    "test-chk",
						Status:  "passing",
						Type:    "ttl",
					},
					EnterpriseMeta: acl.EnterpriseMeta{
						// can only define node checks in default partition
						Namespace: "default",
						Partition: partition,
					},
					WriteRequest: structs.WriteRequest{Token: tc.token},
				}

				var out struct{}
				err := msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out)
				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}
		}
		tcs := []testcase{
			{
				name:          "default partition node with namespaced token denied",
				nodePartition: "default",
				// namespaced token with the namespace-management policy should not be
				// able to register a node.
				token: makeToken(t, `namespace "foo" { `+structs.ACLPolicyNamespaceManagement+` }`),
				deny:  true,
			},
			{
				name:          "wrong partition token",
				nodePartition: "default",
				token:         makeToken(t, `partition "east" { node_prefix "" { policy = "write" } }`),
				deny:          true,
			},
			{
				name:          "correct partition token",
				nodePartition: "east",
				token:         makeToken(t, `partition "east" { node_prefix "" { policy = "write" } }`),
				deny:          false,
			},
			{
				name:          "partition_prefix works",
				nodePartition: "east",
				token:         makeToken(t, `partition_prefix "" { node_prefix "" { policy = "write" } }`),
				deny:          false,
			},
		}
		for _, tc := range tcs {
			t.Run("node: "+tc.name, func(t *testing.T) {
				run(t, tc)
			})
		}
	}

	// Service-level ACLs
	{
		type testcase struct {
			name          string
			svcNamespace  string
			nodePartition string
			token         string
			deny          bool
		}
		run := func(t *testing.T, tc testcase) {
			partition := "default"
			if tc.nodePartition != "" {
				partition = tc.nodePartition
			}

			// Try inserting a service
			{
				req := structs.RegisterRequest{
					Datacenter:     "dc1",
					Node:           "test-node",
					SkipNodeUpdate: true,
					Service: &structs.NodeService{
						Service: "test-svc",
						Port:    8080,
					},
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: tc.svcNamespace,
						Partition: partition,
					},
					WriteRequest: structs.WriteRequest{Token: tc.token},
				}

				var out struct{}
				err := msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out)
				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}

			// Try inserting a service-level check
			{
				req := structs.RegisterRequest{
					Datacenter:     "dc1",
					Node:           "test-node",
					SkipNodeUpdate: true,
					Check: &structs.HealthCheck{
						Node:        "test-node",
						CheckID:     types.CheckID("test-chk"),
						Name:        "test-chk",
						Status:      "passing",
						Type:        "ttl",
						ServiceID:   "web",
						ServiceName: "web",
					},
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: partition,
						Namespace: tc.svcNamespace,
					},
					WriteRequest: structs.WriteRequest{Token: tc.token},
				}
				var out struct{}
				err := msgpackrpc.CallWithCodec(codec, "Catalog.Register", &req, &out)
				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}
		}
		tcs := []testcase{
			{
				name:          "wrong namespace token",
				nodePartition: "default",
				svcNamespace:  "bar",
				token:         makeToken(t, `namespace "foo" { `+structs.ACLPolicyNamespaceManagement+` }`),
				deny:          true,
			},
			{
				name:          "correct namespace token",
				nodePartition: "default",
				svcNamespace:  "bar",
				token:         makeToken(t, `namespace "bar" { `+structs.ACLPolicyNamespaceManagement+` }`),
				deny:          false,
			},
			{
				name:          "wrong partition token",
				nodePartition: "default",
				svcNamespace:  "bar",
				token:         makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "write" } } }`),
				deny:          true,
			},
			{
				name:          "correct partition and namespace",
				nodePartition: "east",
				svcNamespace:  "bar",
				token:         makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "write" } } }`),
				deny:          false,
			},
			{
				name:          "correct namespace but wrong partition",
				nodePartition: "east",
				svcNamespace:  "bar",
				token:         makeToken(t, `namespace "bar" { service_prefix "" { policy = "write" } }`),
				deny:          true,
			},
		}
		for _, tc := range tcs {
			t.Run("service: "+tc.name, func(t *testing.T) {
				run(t, tc)
			})
		}
	}
}

func TestCatalog_ListServices_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert partitions east and west
	insertTestPartitions(t, srv)

	// setup data inside every partition
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "east")

	tokenCache := map[string]string{}
	makeToken := func(t *testing.T, policy string) string {
		if cached, ok := tokenCache[policy]; ok {
			return cached
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		tokenCache[policy] = token.SecretID
		return token.SecretID
	}

	// END SETUP

	type testcase struct {
		name         string
		reqPartition string
		reqNamespace string
		token        string
		expectEmpty  bool
	}
	run := func(t *testing.T, tc testcase) {
		req := structs.DCSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: tc.token},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: tc.reqPartition,
				Namespace: tc.reqNamespace,
			},
		}

		var indexedServices structs.IndexedServices
		err := msgpackrpc.CallWithCodec(codec, "Catalog.ListServices", &req, &indexedServices)

		if tc.expectEmpty {
			// this RPC endpoint doesn't pre-check ACLs but instead just filters the result set.
			require.NoError(t, err)
			// even when the internal map is empty the outer object should be non-nil
			require.NotNil(t, indexedServices)
			// either a nil map or an empty one.
			require.Empty(t, indexedServices.Services)
		} else {
			require.NoError(t, err)
			require.NotNil(t, indexedServices)
			require.Len(t, indexedServices.Services, 1)
			require.Contains(t, indexedServices.Services, "web")
			if tc.reqPartition != "" {
				require.Equal(t, tc.reqPartition, indexedServices.EnterpriseMeta.Partition)
			}
			if tc.reqNamespace != "" {
				require.Equal(t, tc.reqNamespace, indexedServices.EnterpriseMeta.Namespace)
			}
		}
	}
	tcs := []testcase{
		{
			name:         "wrong namespace token",
			reqNamespace: "foo",
			token:        makeToken(t, `namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } }`),
			expectEmpty:  true,
		},
		{
			name:         "correct namespace token",
			reqNamespace: "bar",
			token:        makeToken(t, `namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } }`),
			expectEmpty:  false,
		},
		{
			name:         "wrong partition token",
			reqNamespace: "bar",
			reqPartition: "default",
			token:        makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } } }`),
			expectEmpty:  true,
		},
		{
			name:         "correct partition token",
			reqNamespace: "bar",
			reqPartition: "east",
			token:        makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } } }`),
			expectEmpty:  false,
		},
		{
			name:         "namespace_prefix token returns only requested namespace",
			reqNamespace: "bar",
			reqPartition: "east",
			// we want to assert only 1 service is returned according to the request's namespace
			// not the token's privilege
			token:       makeToken(t, `partition "east" { namespace_prefix "" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } } }`),
			expectEmpty: false,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

// This test will look very similar to TestCatalog_ListServices_Enterprise_ACLs
// but the assertion is slightly different based on the different response.
func TestCatalog_ServiceList_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert partitions east and west
	insertTestPartitions(t, srv)

	// setup data inside every partition
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "east")

	tokenCache := map[string]string{}
	makeToken := func(t *testing.T, policy string) string {
		if cached, ok := tokenCache[policy]; ok {
			return cached
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		tokenCache[policy] = token.SecretID
		return token.SecretID
	}

	// END SETUP

	type testcase struct {
		name         string
		reqPartition string
		reqNamespace string
		token        string
		expectEmpty  bool
	}
	run := func(t *testing.T, tc testcase) {
		req := structs.DCSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: tc.token},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: tc.reqPartition,
				Namespace: tc.reqNamespace,
			},
		}

		var indexedServices structs.IndexedServiceList
		err := msgpackrpc.CallWithCodec(codec, "Catalog.ServiceList", &req, &indexedServices)

		if tc.expectEmpty {
			// this RPC endpoint doesn't pre-check ACLs but instead just filters the result set.
			require.NoError(t, err)
			// even when the internal map is empty the outer object should be non-nil
			require.NotNil(t, indexedServices)
			// either a nil map or an empty one.
			require.Empty(t, indexedServices.Services)
		} else {
			require.NoError(t, err)
			require.NotNil(t, indexedServices)
			require.Len(t, indexedServices.Services, 1)
			svc := indexedServices.Services[0]
			require.Equal(t, "web", svc.Name)
			if tc.reqPartition != "" {
				require.Equal(t, tc.reqPartition, svc.EnterpriseMeta.Partition)
			}
			if tc.reqNamespace != "" {
				require.Equal(t, tc.reqNamespace, svc.EnterpriseMeta.Namespace)
			}
		}
	}
	tcs := []testcase{
		{
			name:         "wrong namespace token",
			reqNamespace: "foo",
			token:        makeToken(t, `namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } }`),
			expectEmpty:  true,
		},
		{
			name:         "correct namespace token",
			reqNamespace: "bar",
			token:        makeToken(t, `namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } }`),
			expectEmpty:  false,
		},
		{
			name:         "wrong partition token",
			reqNamespace: "bar",
			reqPartition: "default",
			token:        makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } } }`),
			expectEmpty:  true,
		},
		{
			name:         "correct partition token",
			reqNamespace: "bar",
			reqPartition: "east",
			token:        makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } } }`),
			expectEmpty:  false,
		},
		{
			name:         "namespace_prefix token returns only requested namespace",
			reqNamespace: "bar",
			reqPartition: "east",
			// we want to assert only 1 service is returned according to the request's namespace
			// not the token's privilege
			token:       makeToken(t, `partition "east" { namespace_prefix "" { service_prefix "" { policy = "read" }  node_prefix "" { policy = "read" } } }`),
			expectEmpty: false,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestCatalog_ServiceNodes_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert partitions east and west
	insertTestPartitions(t, srv)

	// setup data inside every partition
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "east")

	tokenCache := map[string]string{}
	makeToken := func(t *testing.T, policy string) string {
		if cached, ok := tokenCache[policy]; ok {
			return cached
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		tokenCache[policy] = token.SecretID
		return token.SecretID
	}

	// END SETUP

	type testcase struct {
		name         string
		reqPartition string
		reqNamespace string
		connect      bool // is Connect service or not
		token        string
		expectEmpty  bool
	}
	run := func(t *testing.T, tc testcase) {
		req := structs.ServiceSpecificRequest{
			Datacenter:   "dc1",
			ServiceName:  "api",
			QueryOptions: structs.QueryOptions{Token: tc.token},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: tc.reqPartition,
				Namespace: tc.reqNamespace,
			},
			Connect: tc.connect,
		}

		var serviceNodes structs.IndexedServiceNodes
		err := msgpackrpc.CallWithCodec(codec, "Catalog.ServiceNodes", &req, &serviceNodes)

		if tc.expectEmpty {
			// this RPC endpoint doesn't pre-check ACLs (in general) but instead filters the result set
			require.NoError(t, err)
			// even when the internal list of nodes is empty the outer indexing information should be not nil)
			require.NotNil(t, serviceNodes)
			// the internal list of services nodes should be empty
			require.Empty(t, serviceNodes.ServiceNodes)
		} else {
			require.NoError(t, err)
			require.NotNil(t, serviceNodes)
			require.Len(t, serviceNodes.ServiceNodes, 1)
			expectedName := "api"
			if tc.connect {
				expectedName = "api-sidecar-proxy"
			}
			expected := structs.NewServiceID(expectedName, &acl.EnterpriseMeta{
				Namespace: tc.reqNamespace,
				Partition: tc.reqPartition,
			})
			require.Equal(t, expected, serviceNodes.ServiceNodes[0].CompoundServiceID())
		}
	}
	tcs := []testcase{
		{
			name:         "wrong namespace token",
			reqNamespace: "foo",
			token: makeToken(t, `
				namespace "bar" { 
					service_prefix "" { policy = "read" }
					node_prefix "" { policy = "read" }
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct namespace token",
			reqNamespace: "foo",
			token: makeToken(t, `
				namespace "foo" { 
					service_prefix "" { policy = "read" }
					node_prefix "" { policy = "read" }
				}`),
			expectEmpty: false,
		},
		{
			name:         "wrong partition token",
			reqNamespace: "foo",
			reqPartition: "default",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						service_prefix "" { policy = "read" }
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct partition token",
			reqNamespace: "foo",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						service_prefix "" { policy = "read" }
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: false,
		},
		{
			name:         "correct partition token but missing node policy",
			reqNamespace: "foo",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						service_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct partition token but missing service policy",
			reqNamespace: "foo",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "access to proxy but not Connect service",
			reqNamespace: "foo",
			reqPartition: "east",
			connect:      true,
			// This policy grants service:write on east/foo/api-sidecar-proxy but not east/foo/api itself.
			// Usage of this policy SHOULD NOT be sufficient to list the connect nodes for a service.
			token: makeToken(t, `
				partition "east" { 
					namespace "foo" {
						service "api-sidecar-proxy" { 
							policy = "read" 
						}
						node_prefix "" {
							policy = "read"
						}
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "access to Connect service",
			reqNamespace: "foo",
			reqPartition: "east",
			connect:      true,
			token: makeToken(t, `
				partition "east" { 
					namespace "foo" {
						service_prefix "" { policy = "read" }
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: false,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestCatalog_NodeServices_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert partitions east and west
	insertTestPartitions(t, srv)

	// setup data inside every partition
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "east")

	tokenCache := map[string]string{}
	makeToken := func(t *testing.T, policy string) string {
		if cached, ok := tokenCache[policy]; ok {
			return cached
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		tokenCache[policy] = token.SecretID
		return token.SecretID
	}

	// END SETUP

	type testcase struct {
		name         string
		reqPartition string
		reqNamespace string
		token        string
		expectEmpty  bool
	}
	run := func(t *testing.T, tc testcase) {
		req := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			Node:         "test-node",
			QueryOptions: structs.QueryOptions{Token: tc.token},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: tc.reqPartition,
				Namespace: tc.reqNamespace,
			},
		}

		var nodeServices structs.IndexedNodeServices
		err := msgpackrpc.CallWithCodec(codec, "Catalog.NodeServices", &req, &nodeServices)

		if tc.expectEmpty {
			// this RPC endpoint doesn't pre-check ACLs but instead filters the result set
			require.NoError(t, err)

			// make sure the outer struct and the node are all non-nil pointers
			require.NotNil(t, nodeServices)

			// TODO: Confirm below assertions are not required
			// If we do not have node read access (by policy or partition) the pointers below will be nil
			if nodeServices.NodeServices != nil {
				require.NotNil(t, nodeServices.NodeServices)
				require.NotNil(t, nodeServices.NodeServices.Node)
				// the internal list of node services should be empty
				require.Empty(t, nodeServices.NodeServices.Services)
			}
		} else {
			require.NoError(t, err)
			require.NotNil(t, nodeServices)
			require.NotNil(t, nodeServices.NodeServices)
			require.NotNil(t, nodeServices.NodeServices.Node)
			require.Contains(t, nodeServices.NodeServices.Services, "web")
			svc := nodeServices.NodeServices.Services["web"]
			if tc.reqPartition != "" {
				require.Equal(t, tc.reqPartition, svc.Partition)
			}
			if tc.reqNamespace != "" {
				require.Equal(t, tc.reqNamespace, svc.Namespace)
			}
		}
	}
	tcs := []testcase{
		{
			name:         "wrong namespace token",
			reqNamespace: "foo",
			token: makeToken(t, `
				namespace "bar" { 
					service_prefix "" { policy = "read" }
					node_prefix "" { policy = "read" }
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct namespace token",
			reqNamespace: "foo",
			token: makeToken(t, `
				namespace "foo" { 
					service_prefix "" { policy = "read" }
					node_prefix "" { policy = "read" }
				}`),
			expectEmpty: false,
		},
		{
			name:         "wrong partition token",
			reqNamespace: "foo",
			reqPartition: "default",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						service_prefix "" { policy = "read" }
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct partition token",
			reqNamespace: "foo",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						service_prefix "" { policy = "read" }
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: false,
		},
		{
			name:         "correct partition token but missing node policy",
			reqNamespace: "foo",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						service_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct partition token but missing service policy",
			reqNamespace: "foo",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "foo" { 
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestCatalog_NodeServiceList_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert partitions east and west
	insertTestPartitions(t, srv)

	// setup data inside every partition
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "east")

	tokenCache := map[string]string{}
	makeToken := func(t *testing.T, policy string) string {
		if cached, ok := tokenCache[policy]; ok {
			return cached
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		tokenCache[policy] = token.SecretID
		return token.SecretID
	}

	// END SETUP

	type testcase struct {
		name         string
		reqPartition string
		token        string
		expectEmpty  bool
	}
	run := func(t *testing.T, tc testcase) {
		req := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			Node:         "test-node",
			QueryOptions: structs.QueryOptions{Token: tc.token},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: tc.reqPartition,
				Namespace: "bar", // namespace bar has service "web" only
			},
		}

		var nodeServices structs.IndexedNodeServiceList
		err := msgpackrpc.CallWithCodec(codec, "Catalog.NodeServiceList", &req, &nodeServices)

		if tc.expectEmpty {
			// this RPC endpoint doesn't pre-check ACLs but instead filters the result set
			require.NoError(t, err)

			// make sure the outer struct and the node are all non-nil pointers
			require.NotNil(t, nodeServices)
			require.NotNil(t, nodeServices.NodeServices)
			// TODO: Confirm this assertion is not necessary since some tokens may not
			// be able to see the Node.
			// require.NotNil(t, nodeServices.NodeServices.Node)
			// the internal list of node services should be empty
			require.Empty(t, nodeServices.NodeServices.Services)
		} else {
			require.NoError(t, err)
			require.NotNil(t, nodeServices)
			require.NotNil(t, nodeServices.NodeServices)
			require.NotNil(t, nodeServices.NodeServices.Node)
			require.Len(t, nodeServices.NodeServices.Services, 1)
			svc := nodeServices.NodeServices.Services[0]
			if tc.reqPartition != "" {
				require.Equal(t, tc.reqPartition, svc.Partition)
			}
			require.Equal(t, "bar", svc.Namespace)
		}
	}
	tcs := []testcase{
		{
			name: "wrong namespace token",
			token: makeToken(t, `
				namespace "foo" { 
					service_prefix "" { policy = "read" }
					node_prefix "" { policy = "read" }
				}`),
			expectEmpty: true,
		},
		{
			name: "correct namespace token",
			token: makeToken(t, `
				namespace "bar" { 
					service_prefix "" { policy = "read" }
					node_prefix "" { policy = "read" }
				}`),
			expectEmpty: false,
		},
		{
			name:         "wrong partition token",
			reqPartition: "default",
			token: makeToken(t, `
				partition "east" {
					namespace "bar" { 
						service_prefix "" { policy = "read" }
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct partition token",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "bar" { 
						service_prefix "" { policy = "read" }
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: false,
		},
		{
			name:         "correct partition token but missing node policy",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "bar" { 
						service_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
		{
			name:         "correct partition token but missing service policy",
			reqPartition: "east",
			token: makeToken(t, `
				partition "east" {
					namespace "bar" { 
						node_prefix "" { policy = "read" }
					}
				}`),
			expectEmpty: true,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestCatalog_Deregister_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert partitions east and west
	insertTestPartitions(t, srv)

	// setup data inside every partition
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "default")
	setupEnterpriseCatalogData(t, codec, TestDefaultInitialManagementToken, "dc1", "east")

	tokenCache := map[string]string{}
	makeToken := func(t *testing.T, policy string) string {
		t.Helper()
		if cached, ok := tokenCache[policy]; ok {
			return cached
		}
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", policy)
		require.NoError(t, err)
		tokenCache[policy] = token.SecretID
		return token.SecretID
	}

	// END SETUP

	// Service-level ACLs
	// These are run first before Nodes are deregistered
	{
		type testcase struct {
			name          string
			svcNamespace  string
			nodePartition string
			token         string
			deny          bool
		}
		run := func(t *testing.T, tc testcase) {
			partition := "default"
			if tc.nodePartition != "" {
				partition = tc.nodePartition
			}

			t.Cleanup(func() {
				if tc.deny {
					return
				}
				require.NoError(t, upsertTestService(codec, TestDefaultInitialManagementToken, "dc1", "web", "test-node", partition, func(ns *structs.NodeService) {
					ns.Namespace = tc.svcNamespace
				}))
				require.NoError(t, upsertTestCheck(codec, TestDefaultInitialManagementToken, "dc1", "web-chk", "test-node", partition, func(hc *structs.HealthCheck) {
					hc.Namespace = tc.svcNamespace
					hc.ServiceName = "web"
					hc.ServiceID = "web"
				}))
			})

			// Try deleting a service-level check first, since deleting a service also deletes checks
			{
				req := structs.DeregisterRequest{
					CheckID:    "web-chk",
					Datacenter: "dc1",
					Node:       "test-node",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: partition,
						Namespace: tc.svcNamespace,
					},
					WriteRequest: structs.WriteRequest{Token: tc.token},
				}

				var out struct{}
				err := msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &req, &out)

				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}

			// Try deleting a service
			{
				req := structs.DeregisterRequest{
					ServiceID:  "web",
					Datacenter: "dc1",
					Node:       "test-node",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: partition,
						Namespace: tc.svcNamespace,
					},
					WriteRequest: structs.WriteRequest{Token: tc.token},
				}

				var out struct{}
				err := msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &req, &out)

				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}
		}
		tcs := []testcase{
			{
				name:          "wrong namespace token",
				nodePartition: "default",
				svcNamespace:  "bar",
				token:         makeToken(t, `namespace "foo" { `+structs.ACLPolicyNamespaceManagement+` }`),
				deny:          true,
			},
			{
				name:          "correct namespace token",
				nodePartition: "default",
				svcNamespace:  "bar",
				token:         makeToken(t, `namespace "bar" { `+structs.ACLPolicyNamespaceManagement+` }`),
				deny:          false,
			},
			{
				name:          "wrong partition token",
				nodePartition: "default",
				svcNamespace:  "bar",
				token:         makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "write" } } }`),
				deny:          true,
			},
			{
				name:          "correct partition and namespace",
				nodePartition: "east",
				svcNamespace:  "bar",
				token:         makeToken(t, `partition "east" { namespace "bar" { service_prefix "" { policy = "write" } } }`),
				deny:          false,
			},
			{
				name:          "correct namespace but wrong partition",
				nodePartition: "east",
				svcNamespace:  "bar",
				token:         makeToken(t, `namespace "bar" { service_prefix "" { policy = "write" } }`),
				deny:          true,
			},
		}
		for _, tc := range tcs {
			t.Run("service: "+tc.name, func(t *testing.T) {
				run(t, tc)
			})
		}
	}

	// Node-level ACLs
	{
		type testcase struct {
			name          string
			nodePartition string
			token         string
			deny          bool
		}
		run := func(t *testing.T, tc testcase) {
			partition := "default"
			if tc.nodePartition != "" {
				partition = tc.nodePartition
			}

			// Try deleting a node
			{
				req := structs.DeregisterRequest{
					Datacenter:     "dc1",
					Node:           "test-node",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
					WriteRequest:   structs.WriteRequest{Token: tc.token},
				}

				var out struct{}
				err := msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &req, &out)
				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}

			// Try deleting a node-level check
			{
				req := structs.DeregisterRequest{
					CheckID:        "test-node-chk",
					Datacenter:     "dc1",
					Node:           "test-node",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
					WriteRequest:   structs.WriteRequest{Token: tc.token},
				}

				var out struct{}
				err := msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &req, &out)
				if tc.deny {
					requirePermissionDeniedError(t, err)
				} else {
					require.NoError(t, err)
				}
			}
		}
		tcs := []testcase{
			{
				name:          "default partition node with namespaced token denied",
				nodePartition: "default",
				// namespaced token with the namespace-management policy should not be
				// able to register a node.
				token: makeToken(t, `namespace "foo" { `+structs.ACLPolicyNamespaceManagement+` }`),
				deny:  true,
			},
			{
				name:          "wrong partition token",
				nodePartition: "default",
				token:         makeToken(t, `partition "east" { node_prefix "" { policy = "write" } }`),
				deny:          true,
			},
			{
				name:          "correct partition token",
				nodePartition: "east",
				token:         makeToken(t, `partition "east" { node_prefix "" { policy = "write" } }`),
				deny:          false,
			},
			{
				name:          "partition_prefix works",
				nodePartition: "east",
				token:         makeToken(t, `partition_prefix "" { node_prefix "" { policy = "write" } }`),
				deny:          false,
			},
		}
		for _, tc := range tcs {
			t.Run("node: "+tc.name, func(t *testing.T) {
				run(t, tc)
			})
		}
	}
}
