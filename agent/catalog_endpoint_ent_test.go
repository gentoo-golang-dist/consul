//go:build consulent

package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/types"
)

func upsertTestNode(rpc rpcFn, secret, datacenter, name, partition string, modify func(*structs.RegisterRequest)) error {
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
	return rpc(context.Background(), "Catalog.Register", &req, &out)
}

func upsertTestService(rpc rpcFn, secret, datacenter, name, node, partition string, modifyFuncs ...func(*structs.NodeService)) error {
	req := structs.RegisterRequest{
		Datacenter:     datacenter,
		Node:           node,
		SkipNodeUpdate: true,
		Service: &structs.NodeService{
			ID:      name,
			Service: name,
			Port:    8080,
		},
		EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(partition),
		WriteRequest:   structs.WriteRequest{Token: secret},
	}

	for _, modify := range modifyFuncs {
		modify(req.Service)
	}

	var out struct{}
	return rpc(context.Background(), "Catalog.Register", &req, &out)
}

func upsertTestCheck(rpc rpcFn, secret, datacenter, name, node, namespace, partition string, modify func(*structs.HealthCheck)) error {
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
		WriteRequest:   structs.WriteRequest{Token: secret},
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: namespace, Partition: partition},
	}

	if modify != nil {
		modify(req.Check)
	}

	var out struct{}
	err := rpc(context.Background(), "Catalog.Register", &req, &out)
	return err
}

func requireWildcardNSError(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	require.Contains(t, err.Error(), "Cannot use a wildcard namespace with this endpoint")
}

func TestCatalog_Enterprise_RegisterDeregister(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	// insert the test namespace
	_, err := upsertTestNamespace(a.RPC, "", "dc1", "foo", nil)
	require.NoError(t, err)

	// TODO(partitions): test alternate partitions
	require.NoError(t, upsertTestNode(a.RPC, "", "dc1", "test-node", "", nil))

	doRegistration := func(t *testing.T, modifyPayload func(*structs.RegisterRequest), modifyRequest func(*http.Request)) error {
		args := structs.RegisterRequest{
			Datacenter:     "dc1",
			Node:           "test-node",
			SkipNodeUpdate: true,
		}

		// this is meant to register something to a node and not the node itself
		require.NotNil(t, modifyPayload)

		modifyPayload(&args)

		req, err := http.NewRequest("PUT", "/v1/catalog/register", jsonBody(&args))
		require.NoError(t, err)
		if modifyRequest != nil {
			modifyRequest(req)
		}

		resp := httptest.NewRecorder()

		_, err = a.srv.CatalogRegister(resp, req)
		return err
	}

	doDeregistration := func(t *testing.T, modifyPayload func(*structs.DeregisterRequest), modifyRequest func(*http.Request)) error {
		args := structs.DeregisterRequest{
			Datacenter: "dc1",
			Node:       "test-node",
		}

		// this is meant to register something to a node and not the node itself
		require.NotNil(t, modifyPayload)

		modifyPayload(&args)

		req, err := http.NewRequest("PUT", "/v1/catalog/deregister", jsonBody(&args))
		require.NoError(t, err)
		if modifyRequest != nil {
			modifyRequest(req)
		}

		resp := httptest.NewRecorder()

		_, err = a.srv.CatalogDeregister(resp, req)
		return err
	}

	addNSHeader := func(req *http.Request) {
		req.Header.Add("X-Consul-Namespace", "foo")
	}

	addNSQueryParam := func(req *http.Request) {
		addQueryParam(req, "ns", "foo")
	}

	addWildcardNSHeader := func(req *http.Request) {
		req.Header.Add("X-Consul-Namespace", "*")
	}

	requireServiceExistenceInNamespace := func(t *testing.T, svc string, exists bool) {
		req := structs.NodeSpecificRequest{
			Datacenter:     "dc1",
			Node:           "test-node",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		var reply structs.IndexedNodeServices
		require.NoError(t, a.RPC(context.Background(), "Catalog.NodeServices", &req, &reply))

		for svcID := range reply.NodeServices.Services {
			if svcID == svc {
				if !exists {
					require.Failf(t, "Service exists in namespace foo when it shouldn't", "Service: %q, Services: %+v", svc, reply.NodeServices.Services)
				}
				return
			}
		}
		if exists {
			require.Failf(t, "Missing service in namespace foo", "Service: %q, Services: %+v", svc, reply.NodeServices.Services)
		}
	}

	requireCheckExistenceInNamespace := func(t *testing.T, chkID types.CheckID, exists bool) {
		req := structs.NodeSpecificRequest{
			Datacenter:     "dc1",
			Node:           "test-node",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}

		var reply structs.IndexedHealthChecks
		require.NoError(t, a.RPC(context.Background(), "Health.NodeChecks", &req, &reply))

		for _, hc := range reply.HealthChecks {
			if hc.CheckID == chkID {
				if !exists {
					require.Failf(t, "Check exists in namespace foo when it shouldnt", "Check: %q", string(chkID))
				}
				return
			}
		}
		if exists {
			require.Failf(t, "Missing check in namespace foo", "Check: %q", string(chkID))
		}
	}

	t.Run("service-register-no-wildcard", func(t *testing.T) {
		err := doRegistration(t, func(r *structs.RegisterRequest) {
			r.Service = &structs.NodeService{
				ID:      "web",
				Service: "web",
				Port:    1,
			}
		}, addWildcardNSHeader)

		requireWildcardNSError(t, err)
	})

	t.Run("service-register", func(t *testing.T) {
		require.NoError(t, doRegistration(t, func(r *structs.RegisterRequest) {
			r.Service = &structs.NodeService{
				ID:      "web",
				Service: "web",
				Port:    1,
			}
		}, addNSHeader))

		requireServiceExistenceInNamespace(t, "web", true)
	})

	t.Run("service-register-ns-payload", func(t *testing.T) {
		require.NoError(t, doRegistration(t, func(r *structs.RegisterRequest) {
			r.Service = &structs.NodeService{
				ID:             "api",
				Service:        "api",
				Port:           2,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			}
		}, nil))

		requireServiceExistenceInNamespace(t, "api", true)
	})

	t.Run("check-register-no-wildcar", func(t *testing.T) {
		err := doRegistration(t, func(r *structs.RegisterRequest) {
			r.Checks = structs.HealthChecks{
				&structs.HealthCheck{
					Node:        "test-node",
					CheckID:     "web-chk",
					Name:        "web-chk",
					Status:      "passing",
					ServiceID:   "web",
					ServiceName: "web",
					Type:        "ttl",
				},
			}
		}, addWildcardNSHeader)

		requireWildcardNSError(t, err)
	})

	t.Run("check-register", func(t *testing.T) {
		require.NoError(t, doRegistration(t, func(r *structs.RegisterRequest) {
			r.Checks = structs.HealthChecks{
				&structs.HealthCheck{
					Node:        "test-node",
					CheckID:     "web-chk",
					Name:        "web-chk",
					Status:      "passing",
					ServiceID:   "web",
					ServiceName: "web",
					Type:        "ttl",
				},
			}
		}, addNSQueryParam))

		requireCheckExistenceInNamespace(t, "web-chk", true)
	})

	t.Run("check-register-ns-payload", func(t *testing.T) {
		require.NoError(t, doRegistration(t, func(r *structs.RegisterRequest) {
			r.Checks = structs.HealthChecks{
				&structs.HealthCheck{
					Node:           "test-node",
					CheckID:        "api-chk",
					Name:           "api-chk",
					Status:         "passing",
					ServiceID:      "api",
					ServiceName:    "api",
					Type:           "ttl",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
			}
		}, nil))

		requireCheckExistenceInNamespace(t, "api-chk", true)
	})

	t.Run("check-deregister", func(t *testing.T) {
		require.NoError(t, doDeregistration(t, func(r *structs.DeregisterRequest) {
			r.CheckID = "web-chk"
		}, addNSHeader))

		requireCheckExistenceInNamespace(t, "web-chk", false)
	})

	t.Run("check-deregister-ns-payload", func(t *testing.T) {
		require.NoError(t, doDeregistration(t, func(r *structs.DeregisterRequest) {
			r.CheckID = "api-chk"
			r.EnterpriseMeta.Namespace = "foo"
		}, nil))

		requireCheckExistenceInNamespace(t, "api-chk", false)
	})

	t.Run("check-deregister-wildcard-ns", func(t *testing.T) {
		err := doDeregistration(t, func(r *structs.DeregisterRequest) {
			r.CheckID = "api-chk"
		}, addWildcardNSHeader)

		requireWildcardNSError(t, err)
	})

	t.Run("service-deregister", func(t *testing.T) {
		require.NoError(t, doDeregistration(t, func(r *structs.DeregisterRequest) {
			r.ServiceID = "web"
		}, addNSQueryParam))

		requireServiceExistenceInNamespace(t, "web", false)
	})

	t.Run("service-deregister-ns-payload", func(t *testing.T) {
		require.NoError(t, doDeregistration(t, func(r *structs.DeregisterRequest) {
			r.ServiceID = "api"
			r.EnterpriseMeta.Namespace = "foo"
		}, nil))

		requireServiceExistenceInNamespace(t, "api", false)
	})

	t.Run("service-deregister-wildcard-ns", func(t *testing.T) {
		err := doDeregistration(t, func(r *structs.DeregisterRequest) {
			r.ServiceID = "api"
		}, addWildcardNSHeader)

		requireWildcardNSError(t, err)
	})
}

func genServiceNamespaceSetter(ns string) func(*structs.NodeService) {
	return func(svc *structs.NodeService) {
		svc.EnterpriseMeta.Namespace = ns
	}
}

func genCheckNamespaceSetter(ns string) func(*structs.HealthCheck) {
	return func(chk *structs.HealthCheck) {
		chk.EnterpriseMeta.Namespace = ns
	}
}

func genCheckPartitionSetter(partition string) func(*structs.HealthCheck) {
	return func(chk *structs.HealthCheck) {
		chk.EnterpriseMeta.Partition = partition
	}
}

func genServicePartitionSetter(partition string) func(*structs.NodeService) {
	return func(svc *structs.NodeService) {
		svc.EnterpriseMeta.Partition = partition
	}
}

// This function creates the following:
//
// Namespace "foo"
// Namespace "bar"
// Partition "team_a"
// Node "test-node"
// Service foo/web
// Service bar/web
// Service foo/api
// Service foo/api-sidecar-proxy
// Check foo/web-chk for service foo/web
// Check bar/web-chk for service bar/web
// Check foo/api-chk for service foo/api
// Check foo/api-proxy-chk for service foo/api-sidecar-proxy
func setupEnterpriseCatalogData(t *testing.T, a *TestAgent, secret, dc string) {
	t.Helper()

	assignFooNSToService := genServiceNamespaceSetter("foo")
	assignBarNSToService := genServiceNamespaceSetter("bar")

	assignPartitionAToService := genServicePartitionSetter("a")
	assignPartitionBToService := genServicePartitionSetter("b")

	// insert the test namespace
	_, err := upsertTestNamespace(a.RPC, secret, dc, "foo", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespace(a.RPC, secret, dc, "bar", nil)
	require.NoError(t, err)

	_, err = upsertTestPartition(a.rpcClientPartitions, secret, "a", nil)
	require.NoError(t, err)

	_, err = upsertTestPartition(a.rpcClientPartitions, secret, "b", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespaceInPartition(a.RPC, secret, dc, "foo", "a", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespaceInPartition(a.RPC, secret, dc, "foo", "b", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespaceInPartition(a.RPC, secret, dc, "bar", "a", nil)
	require.NoError(t, err)

	_, err = upsertTestNamespaceInPartition(a.RPC, secret, dc, "bar-b", "b", nil)
	require.NoError(t, err)

	_, err = upsertTestSamenessGroup(a.RPC, secret, "test-sameness-group", "b", dc,
		[]structs.SamenessGroupMember{
			{Partition: "b"},
			{Partition: "a"}}, nil)
	require.NoError(t, err)

	require.NoError(t, upsertTestNode(a.RPC, secret, dc, "test-node", "", nil))
	require.NoError(t, upsertTestNode(a.RPC, secret, dc, "test-node-two", "a", nil))
	require.NoError(t, upsertTestNode(a.RPC, secret, dc, "test-node-three", "b", nil))

	require.NoError(t, upsertTestService(a.RPC, secret, dc, "web", "test-node", "", assignFooNSToService))
	require.NoError(t, upsertTestService(a.RPC, secret, dc, "web", "test-node", "", assignBarNSToService))
	require.NoError(t, upsertTestService(a.RPC, secret, dc, "billing", "test-node-two", "a", assignPartitionAToService, assignFooNSToService)) // manual assignment of partition to service
	require.NoError(t, upsertTestService(a.RPC, secret, dc, "login", "test-node-two", "a", assignBarNSToService))                              // inherit partition from node
	require.NoError(t, upsertTestService(a.RPC, secret, dc, "api", "test-node", "", assignFooNSToService))
	require.NoError(t, upsertTestService(a.RPC, secret, dc, "api-sidecar-proxy", "test-node", "", func(svc *structs.NodeService) {
		assignFooNSToService(svc)
		svc.Kind = structs.ServiceKindConnectProxy
		svc.Proxy.DestinationServiceName = "api"
		svc.Proxy.DestinationServiceID = "api"
	}))

	require.NoError(t, upsertTestService(a.RPC, secret, dc, "sameness-group-service", "test-node-two", "a", assignPartitionAToService, assignFooNSToService))   // manual assignment of partition to service
	require.NoError(t, upsertTestService(a.RPC, secret, dc, "sameness-group-service", "test-node-three", "b", assignPartitionBToService, assignFooNSToService)) // manual assignment of partition to service

	require.NoError(t, upsertTestCheck(a.RPC, secret, dc, "sameness-group-service-chk", "test-node-two", "foo", "a", func(hc *structs.HealthCheck) {
		hc.ServiceName = "sameness-group-service"
		hc.ServiceID = "sameness-group-service"
	}))
	require.NoError(t, upsertTestCheck(a.RPC, secret, dc, "sameness-group-service-chk", "test-node-three", "foo", "b", func(hc *structs.HealthCheck) {
		hc.ServiceName = "sameness-group-service"
		hc.ServiceID = "sameness-group-service"
	}))

	require.NoError(t, upsertTestCheck(a.RPC, secret, dc, "web-chk", "test-node", "foo", "", func(hc *structs.HealthCheck) {
		hc.ServiceName = "web"
		hc.ServiceID = "web"
	}))

	require.NoError(t, upsertTestCheck(a.RPC, secret, dc, "web-chk", "test-node", "bar", "", func(hc *structs.HealthCheck) {
		hc.ServiceName = "web"
		hc.ServiceID = "web"
	}))

	require.NoError(t, upsertTestCheck(a.RPC, secret, dc, "api-chk", "test-node", "foo", "", func(hc *structs.HealthCheck) {
		hc.ServiceName = "api"
		hc.ServiceID = "api"
	}))

	require.NoError(t, upsertTestCheck(a.RPC, secret, dc, "api-proxy-chk", "test-node", "foo", "", func(hc *structs.HealthCheck) {
		hc.ServiceName = "api-sidecar-proxy"
		hc.ServiceID = "api-sidecar-proxy"
	}))
}

// This test is meant to handle all the various listing operations which is most of the
// Catalog HTTP API besides the registration and deregistration. It is done this way so that
// we can setup 1 test agent and prime some data and then test out all the various endpoints
// as they are just read-only operations anyways. This prevents having to spin up tons more
// concurrent test agents.
func TestCatalog_Enterprise_Listings(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	setupEnterpriseCatalogData(t, a, "", "dc1")

	newTestRequest := func(t *testing.T, path string) (*http.Request, *httptest.ResponseRecorder) {
		req, err := http.NewRequest("GET", path, nil)
		require.NoError(t, err)
		return req, httptest.NewRecorder()
	}

	t.Run("list-services-no-wildcard", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/services")
		addQueryParam(req, "ns", "*")

		_, err := a.srv.CatalogServices(resp, req)

		requireWildcardNSError(t, err)
	})

	t.Run("service-nodes-no-wildcard", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/service/web")
		addQueryParam(req, "ns", "*")

		_, err := a.srv.CatalogServiceNodes(resp, req)

		requireWildcardNSError(t, err)
	})

	t.Run("node-services-map-no-wildcard", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/node/test-node")
		addQueryParam(req, "ns", "*")

		_, err := a.srv.CatalogNodeServices(resp, req)

		requireWildcardNSError(t, err)
	})

	t.Run("list-services", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/services")
		addQueryParam(req, "ns", "bar")

		raw, err := a.srv.CatalogServices(resp, req)
		require.NoError(t, err)
		require.Equal(t, structs.Services{"web": []string{}}, raw)
	})

	t.Run("list-services-partition", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/services")
		addQueryParam(req, "partition", "a")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.CatalogServices(resp, req)
		require.NoError(t, err)
		require.Equal(t, structs.Services{"billing": []string{}, "sameness-group-service": []string{}}, raw)
	})

	t.Run("list-nodes-for-service", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/service/web")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.CatalogServiceNodes(resp, req)
		require.NoError(t, err)

		services, ok := raw.(structs.ServiceNodes)
		require.True(t, ok)
		require.Len(t, services, 1)
		require.Equal(t, "test-node", services[0].Node)
		require.Equal(t, "foo", services[0].NamespaceOrDefault())
		require.Equal(t, "web", services[0].ServiceName)
	})

	t.Run("list-nodes-for-connect-service", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/connect/api")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.CatalogConnectServiceNodes(resp, req)
		require.NoError(t, err)

		services, ok := raw.(structs.ServiceNodes)
		require.True(t, ok)
		require.Len(t, services, 1)
		require.Equal(t, "test-node", services[0].Node)
		require.Equal(t, "foo", services[0].NamespaceOrDefault())
		require.Equal(t, "api-sidecar-proxy", services[0].ServiceName)
	})

	t.Run("list-node-services-map", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/node/test-node")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.CatalogNodeServices(resp, req)
		require.NoError(t, err)

		services, ok := raw.(*structs.NodeServices)
		require.True(t, ok)
		require.Equal(t, "test-node", services.Node.Node)

		serviceIDs := make(map[structs.ServiceID]struct{})
		for _, svc := range services.Services {
			serviceIDs[svc.CompoundServiceID()] = struct{}{}
		}

		expected := map[structs.ServiceID]struct{}{
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}):               {},
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}):               {},
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}): {},
		}
		require.Equal(t, expected, serviceIDs)
	})

	t.Run("list-node-services-wildcard", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/node-services/test-node")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.CatalogNodeServiceList(resp, req)
		require.NoError(t, err)

		services, ok := raw.(*structs.NodeServiceList)
		require.True(t, ok)
		require.Equal(t, "default", services.Node.Partition)
		require.Equal(t, "test-node", services.Node.Node)

		serviceIDs := make(map[structs.ServiceID]struct{})
		for _, svc := range services.Services {
			serviceIDs[svc.CompoundServiceID()] = struct{}{}
		}

		expected := map[structs.ServiceID]struct{}{
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}):               {},
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "bar"}):               {},
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}):               {},
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}): {},
		}
		require.Equal(t, expected, serviceIDs)
	})

	t.Run("list-node-services-wildcard-in-partition-without-request-parameter", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/node-services/test-node-two")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.CatalogNodeServiceList(resp, req)
		require.NoError(t, err)

		services, ok := raw.(*structs.NodeServiceList)
		require.True(t, ok)
		require.Nil(t, services.Node)
	})

	t.Run("list-node-services-wildcard-in-partition", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/node-services/test-node-two")
		addQueryParam(req, "partition", "a")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.CatalogNodeServiceList(resp, req)
		require.NoError(t, err)

		services, ok := raw.(*structs.NodeServiceList)
		require.True(t, ok)
		require.NotNil(t, services.Node)
		require.Equal(t, "a", services.Node.Partition)
		require.Equal(t, "test-node-two", services.Node.Node)

		serviceIDs := make(map[structs.ServiceID]struct{})
		for _, svc := range services.Services {
			serviceIDs[svc.CompoundServiceID()] = struct{}{}
		}

		expected := map[structs.ServiceID]struct{}{
			structs.NewServiceID("billing", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}):                {},
			structs.NewServiceID("login", &acl.EnterpriseMeta{Namespace: "bar", Partition: "a"}):                  {},
			structs.NewServiceID("sameness-group-service", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}): {},
		}
		require.Equal(t, expected, serviceIDs)
	})

	t.Run("list-node-services", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/node-services/test-node")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.CatalogNodeServiceList(resp, req)
		require.NoError(t, err)

		services, ok := raw.(*structs.NodeServiceList)
		require.True(t, ok)
		require.Equal(t, "test-node", services.Node.Node)

		serviceIDs := make(map[structs.ServiceID]struct{})
		for _, svc := range services.Services {
			serviceIDs[svc.CompoundServiceID()] = struct{}{}
		}

		expected := map[structs.ServiceID]struct{}{
			structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}):               {},
			structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}):               {},
			structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}): {},
		}
		require.Equal(t, expected, serviceIDs)
	})

	t.Run("list-node-services-in-partition-without-request-parameter", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/catalog/node-services/test-node-two")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.CatalogNodeServiceList(resp, req)
		require.NoError(t, err)

		services, ok := raw.(*structs.NodeServiceList)
		require.True(t, ok)
		require.Nil(t, services.Node)
	})

	t.Run("list-node-services-in-partition", func(t *testing.T) {
		for _, ns := range []string{"", "foo", "bar"} {
			t.Run("ns-"+ns, func(t *testing.T) {
				req, resp := newTestRequest(t, "/v1/catalog/node-services/test-node-two")
				addQueryParam(req, "partition", "a")
				addQueryParam(req, "ns", ns)

				raw, err := a.srv.CatalogNodeServiceList(resp, req)
				require.NoError(t, err)

				services, ok := raw.(*structs.NodeServiceList)
				require.True(t, ok)
				require.Equal(t, "a", services.Node.Partition)
				require.Equal(t, "test-node-two", services.Node.Node)

				serviceIDs := make(map[structs.ServiceID]struct{})
				for _, svc := range services.Services {
					serviceIDs[svc.CompoundServiceID()] = struct{}{}
				}

				switch ns {
				case "":
					require.Empty(t, serviceIDs)
				case "foo":
					expected := map[structs.ServiceID]struct{}{
						structs.NewServiceID("billing", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}):                {},
						structs.NewServiceID("sameness-group-service", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}): {},
					}
					require.Equal(t, expected, serviceIDs)
				case "bar":
					expected := map[structs.ServiceID]struct{}{
						structs.NewServiceID("login", &acl.EnterpriseMeta{Namespace: "bar", Partition: "a"}): {},
					}
					require.Equal(t, expected, serviceIDs)
				}
			})
		}
	})
}
