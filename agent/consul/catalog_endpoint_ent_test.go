//go:build consulent
// +build consulent

package consul

import (
	"net/rpc"
	"os"
	"testing"

	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbpartition"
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
		EnterpriseMeta: structs.EnterpriseMeta{Partition: partition},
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
func catalogDeregister(codec rpc.ClientCodec, secret, datacenter, node string, modify func(*structs.DeregisterRequest)) error {
	req := structs.DeregisterRequest{
		Datacenter:   datacenter,
		Node:         node,
		WriteRequest: structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&req)
	}

	var out struct{}
	return msgpackrpc.CallWithCodec(codec, "Catalog.Deregister", &req, &out)
}

// deleteTestNode is a helper to issue an RPC to Catalog.Deregister to deregister a node
func deleteTestNode(codec rpc.ClientCodec, secret, datacenter, node string, modify func(*structs.DeregisterRequest)) error {
	return catalogDeregister(codec, secret, datacenter, node, modify)
}

// deleteTestService is a helper to issue an RPC to Catalog.Deregister to deregister a service
func deleteTestService(codec rpc.ClientCodec, secret, datacenter, svc, node string, modify func(*structs.DeregisterRequest)) error {
	return catalogDeregister(codec, secret, datacenter, node, func(req *structs.DeregisterRequest) {
		req.ServiceID = svc
		if modify != nil {
			modify(req)
		}
	})
}

// deleteTestCheck is a helper to issue an RPC to Catalog.Deregister to deregister a check
func deleteTestCheck(codec rpc.ClientCodec, secret, datacenter string, check types.CheckID, node string, modify func(*structs.DeregisterRequest)) error {
	return catalogDeregister(codec, secret, datacenter, node, func(req *structs.DeregisterRequest) {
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

// setupEnterpriseCatalogData is used to prime a test agent with some basice namespaces and
// catalog data that can be used for other testing. The following resources will be created:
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
func setupEnterpriseCatalogData(t *testing.T, codec rpc.ClientCodec, secret, dc string) {
	t.Helper()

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

	// TODO(partitions): add partitions and namespaced partitions here to get wider coverage

	// insert the test namespace
	err := upsertTestNamespace(codec, secret, dc, "foo", nil)
	require.NoError(t, err)

	err = upsertTestNamespace(codec, secret, dc, "bar", nil)
	require.NoError(t, err)

	require.NoError(t, upsertTestNode(codec, secret, dc, "test-node", "default", nil))
	require.NoError(t, upsertTestCheck(codec, secret, dc, "test-node-chk", "test-node", "default", nil))

	require.NoError(t, upsertTestService(codec, secret, dc, "web", "test-node", "default", assignFooNSToService))
	require.NoError(t, upsertTestService(codec, secret, dc, "web", "test-node", "default", assignBarNSToService))
	require.NoError(t, upsertTestService(codec, secret, dc, "api", "test-node", "default", assignFooNSToService))
	require.NoError(t, upsertTestService(codec, secret, dc, "api-sidecar-proxy", "test-node", "default", func(svc *structs.NodeService) {
		assignFooNSToService(svc)
		svc.Kind = structs.ServiceKindConnectProxy
		svc.Proxy.DestinationServiceName = "api"
		svc.Proxy.DestinationServiceID = "api"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "web-chk", "test-node", "default", func(hc *structs.HealthCheck) {
		assignFooNSToCheck(hc)
		hc.ServiceName = "web"
		hc.ServiceID = "web"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "web-chk", "test-node", "default", func(hc *structs.HealthCheck) {
		assignBarNSToCheck(hc)
		hc.ServiceName = "web"
		hc.ServiceID = "web"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "api-chk", "test-node", "default", func(hc *structs.HealthCheck) {
		assignFooNSToCheck(hc)
		hc.ServiceName = "api"
		hc.ServiceID = "api"
	}))

	require.NoError(t, upsertTestCheck(codec, secret, dc, "api-proxy-chk", "test-node", "default", func(hc *structs.HealthCheck) {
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

	masterToken := "4c24fa41-31e6-4088-b93e-4d4b0049e005"

	dir, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLMasterToken = masterToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})

	defer os.RemoveAll(dir)
	defer srv.Shutdown()

	codec := rpcClient(t, srv)

	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1")
	waitForLeaderEstablishment(t, srv)

	_, err := upsertTestCustomizedNamespace(codec, masterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooToken, err := upsertTestToken(codec, masterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	nodeName := uniqueNodeName(t.Name())
	nodeID := types.NodeID("9134c3bc-fffa-409a-a29f-09528ceb8220")

	// register a node with the masterToken
	nodeRegistration := structs.RegisterRequest{
		Datacenter:   "dc1",
		ID:           nodeID,
		Node:         nodeName,
		Address:      "127.0.0.1",
		WriteRequest: structs.WriteRequest{Token: masterToken},
	}
	var out struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Catalog.Register", &nodeRegistration, &out))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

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

		_, services, err := srv.fsm.State().ServiceNodes(nil, "db", &fooMeta)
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

		_, services, err := srv.fsm.State().ServiceNodes(nil, "db", &fooMeta)
		require.NoError(t, err)
		require.Len(t, services, 0)
	})
}

func TestCatalog_Enterprise_ACLs(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	setupEnterpriseCatalogData(t, codec, TestDefaultMasterToken, "dc1")

	// TODO(partitions): assert stuff about partitions after they're added to setupEnterpriseCatalogData

	// create a bunch of tokens needed by the various test cases
	fooToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	barToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "bar"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	// this policy grants service:write on foo/api-sidecar-proxy but explicitly does not grant any read or write on foo/api
	// therefore usage of this policy SHOULD NOT be sufficient list the connect nodes for a service even though it grants
	// service:write on the proxy service itself.
	limitedPolicy, err := upsertTestCustomizedPolicy(codec, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Namespace = "foo"
		policy.Rules = `service "api-sidecar-proxy" { policy = "read" }`
	})
	require.NoError(t, err)
	limitedToken, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{ID: limitedPolicy.ID},
		}
	})
	require.NoError(t, err)

	// -------------------------------------------------------------------------------
	// Catalog.Register ACL Checks
	// -------------------------------------------------------------------------------
	t.Run("register-node-denied", func(t *testing.T) {
		// namespaced token with the namespace-management policy should not be able to register a node
		requirePermissionDeniedError(t, upsertTestNode(codec, fooToken.SecretID, "dc1", "denied-node", "default", nil))
	})

	t.Run("register-node-check-denied", func(t *testing.T) {
		requirePermissionDeniedError(t, upsertTestCheck(codec, fooToken.SecretID, "dc1", "denied-chk", "test-node", "default", func(req *structs.HealthCheck) {
			// without this we get a different error for attempting to define a node-level check outside the default namespace due to namespace
			// inference by the token.
			req.EnterpriseMeta.Namespace = "default"
		}))
	})

	t.Run("register-service-denied", func(t *testing.T) {
		requirePermissionDeniedError(t, upsertTestService(codec, fooToken.SecretID, "dc1", "denied-svc", "test-node", "default", func(req *structs.NodeService) {
			req.EnterpriseMeta.Namespace = "bar"
		}))
	})

	t.Run("register-service-allowed", func(t *testing.T) {
		require.NoError(t, upsertTestService(codec, fooToken.SecretID, "dc1", "allowed-svc", "test-node", "default", func(req *structs.NodeService) {
			req.EnterpriseMeta.Namespace = "foo"
		}))
	})

	t.Run("register-check-denied-ns", func(t *testing.T) {
		requirePermissionDeniedError(t, upsertTestCheck(codec, barToken.SecretID, "dc1", "denied-chk", "test-node", "default", func(req *structs.HealthCheck) {
			req.EnterpriseMeta.Namespace = "foo"
			req.ServiceName = "web"
			req.ServiceID = "web"
		}))
	})

	t.Run("register-check-allowed-ns", func(t *testing.T) {
		require.NoError(t, upsertTestCheck(codec, barToken.SecretID, "dc1", "denied-chk", "test-node", "default", func(req *structs.HealthCheck) {
			req.EnterpriseMeta.Namespace = "bar"
			req.ServiceName = "web"
			req.ServiceID = "web"
		}))
	})

	// -------------------------------------------------------------------------------
	// Catalog.ListServices ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("list-services-denied", func(t *testing.T) {
		indexedServices, err := catalogListServices(codec, barToken.SecretID, "dc1", func(req *structs.DCSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
		})
		// this RPC endpoint doesn't pre-check ACLs but instead just filters the result set.
		require.NoError(t, err)
		// even when the internal map is empty the outer object should be non-nil
		require.NotNil(t, indexedServices)
		// either a nil map or an empty one.
		require.Empty(t, indexedServices.Services)
	})

	t.Run("list-services-allowed", func(t *testing.T) {
		indexedServices, err := catalogListServices(codec, barToken.SecretID, "dc1", func(req *structs.DCSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		require.NoError(t, err)
		require.NotNil(t, indexedServices)
		require.Len(t, indexedServices.Services, 1)
		require.Contains(t, indexedServices.Services, "web")
		require.Equal(t, "bar", indexedServices.EnterpriseMeta.Namespace)
	})

	// -------------------------------------------------------------------------------
	// Catalog.ServiceList ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("service-list-denied", func(t *testing.T) {
		indexedServices, err := catalogServiceList(codec, barToken.SecretID, "dc1", func(req *structs.DCSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
		})
		// this RPC endpoint doesn't pre-check ACLs but instead just filters the result set.
		require.NoError(t, err)
		// even when the internal map is empty the outer object should be non-nil
		require.NotNil(t, indexedServices)
		// either a nil map or an empty one.
		require.Empty(t, indexedServices.Services)
	})

	t.Run("service-list-allowed", func(t *testing.T) {
		indexedServices, err := catalogServiceList(codec, barToken.SecretID, "dc1", func(req *structs.DCSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		require.NoError(t, err)
		require.NotNil(t, indexedServices)
		require.Len(t, indexedServices.Services, 1)
		require.Equal(t, structs.ServiceName{Name: "web", EnterpriseMeta: structs.EnterpriseMeta{Partition: pbpartition.DefaultName, Namespace: "bar"}}, indexedServices.Services[0])
	})

	// -------------------------------------------------------------------------------
	// Catalog.ServiceNodes ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("service-nodes-denied", func(t *testing.T) {
		serviceNodes, err := catalogServiceNodes(codec, barToken.SecretID, "dc1", "web", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
		})
		// this RPC endpoint doesn't pre-check ACLs (in general) but instead filters the result set
		require.NoError(t, err)
		// even when the internal list of nodes is empty the outer indexing information should be not nil)
		require.NotNil(t, serviceNodes)
		// the internal list of services nodes should be empty
		require.Empty(t, serviceNodes.ServiceNodes)
	})

	t.Run("service-nodes-allowed", func(t *testing.T) {
		serviceNodes, err := catalogServiceNodes(codec, barToken.SecretID, "dc1", "web", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		require.NoError(t, err)
		require.NotNil(t, serviceNodes)
		require.Len(t, serviceNodes.ServiceNodes, 1)
		expected := structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "bar"})
		require.Equal(t, expected, serviceNodes.ServiceNodes[0].CompoundServiceID())
	})

	t.Run("connect-service-nodes-denied", func(t *testing.T) {
		// when listing Connect capable service nodes we do pre-check for service:read on the destination service prior to filtering
		// the final service node list. This test ensures that even when we would have permissions on the proxy service, if we don't
		// have permissions on the main service, then we still get an empty response.
		serviceNodes, err := catalogServiceNodes(codec, limitedToken.SecretID, "dc1", "api", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
			req.Connect = true
		})
		// this RPC endpoint doesn't pre-check ACLs (in general) but instead filters the result set
		require.NoError(t, err)
		// even when the internal list of nodes is empty the outer indexing information should be not nil)
		require.NotNil(t, serviceNodes)
		// the internal list of services nodes should be empty
		require.Empty(t, serviceNodes.ServiceNodes)
	})

	t.Run("connect-service-nodes-allowed", func(t *testing.T) {
		serviceNodes, err := catalogServiceNodes(codec, fooToken.SecretID, "dc1", "api", func(req *structs.ServiceSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
			req.Connect = true
		})
		require.NoError(t, err)
		require.NotNil(t, serviceNodes)
		require.Len(t, serviceNodes.ServiceNodes, 1)
		expected := structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"})
		require.Equal(t, expected, serviceNodes.ServiceNodes[0].CompoundServiceID())
	})

	// -------------------------------------------------------------------------------
	// Catalog.NodeServices ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("node-services-denied", func(t *testing.T) {
		nodeServices, err := catalogNodeServices(codec, barToken.SecretID, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
		})
		// this RPC endpoint doesn't pre-check ACLsbut instead filters the result set
		require.NoError(t, err)
		// make sure the outer struct and the node are all non-nil pointers
		require.NotNil(t, nodeServices)
		require.NotNil(t, nodeServices.NodeServices)
		require.NotNil(t, nodeServices.NodeServices.Node)
		// the internal list of node services should be empty
		require.Empty(t, nodeServices.NodeServices.Services)
	})

	t.Run("node-services-allowed", func(t *testing.T) {
		nodeServices, err := catalogNodeServices(codec, barToken.SecretID, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		// this RPC endpoint doesn't pre-check ACLsbut instead filters the result set
		require.NoError(t, err)
		// make sure the outer struct and the node are all non-nil pointers
		require.NotNil(t, nodeServices)
		require.NotNil(t, nodeServices.NodeServices)
		require.NotNil(t, nodeServices.NodeServices.Node)
		// the internal list of node services should be empty
		require.Len(t, nodeServices.NodeServices.Services, 1)
		require.Contains(t, nodeServices.NodeServices.Services, "web")
		svc := nodeServices.NodeServices.Services["web"]
		require.Equal(t, "bar", svc.EnterpriseMeta.Namespace)
	})

	// -------------------------------------------------------------------------------
	// Catalog.NodeServiceList ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("node-service-list-denied", func(t *testing.T) {
		nodeServices, err := catalogNodeServiceList(codec, barToken.SecretID, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "foo"
		})
		// this RPC endpoint doesn't pre-check ACLsbut instead filters the result set
		require.NoError(t, err)
		// make sure the outer struct and the node are all non-nil pointers
		require.NotNil(t, nodeServices)
		require.NotNil(t, nodeServices.NodeServices)
		require.NotNil(t, nodeServices.NodeServices.Node)
		// the internal list of node services should be empty
		require.Empty(t, nodeServices.NodeServices.Services)
	})

	t.Run("node-service-list-allowed", func(t *testing.T) {
		nodeServices, err := catalogNodeServiceList(codec, barToken.SecretID, "dc1", "test-node", func(req *structs.NodeSpecificRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		})
		// this RPC endpoint doesn't pre-check ACLsbut instead filters the result set
		require.NoError(t, err)
		// make sure the outer struct and the node are all non-nil pointers
		require.NotNil(t, nodeServices)
		require.NotNil(t, nodeServices.NodeServices)
		require.NotNil(t, nodeServices.NodeServices.Node)
		// the internal list of node services should be empty
		require.Len(t, nodeServices.NodeServices.Services, 1)
		svc := nodeServices.NodeServices.Services[0]
		require.Equal(t, "web", svc.Service)
		require.Equal(t, "bar", svc.EnterpriseMeta.Namespace)
	})

	// -------------------------------------------------------------------------------
	// Catalog.Deregister ACL Checks
	// -------------------------------------------------------------------------------

	t.Run("deregister-check-denied-ns", func(t *testing.T) {
		requirePermissionDeniedError(t, deleteTestCheck(codec, barToken.SecretID, "dc1", "web-chk", "test-node", func(req *structs.DeregisterRequest) {
			req.EnterpriseMeta.Namespace = "foo"
		}))
	})

	t.Run("deregister-check-allowed-ns", func(t *testing.T) {
		require.NoError(t, deleteTestCheck(codec, barToken.SecretID, "dc1", "web-chk", "test-node", func(req *structs.DeregisterRequest) {
			req.EnterpriseMeta.Namespace = "bar"
		}))
	})
}
