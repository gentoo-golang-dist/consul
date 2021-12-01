//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
)

func TestInternalEndpoints_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	// prime the catalog with some data that we can query
	setupEnterpriseCatalogData(t, a, "", "dc1")

	// this can come after the setup func above because that
	// setup function only requires that leadership has been
	// established. We are calling this WaitForTestAgent to
	// ensure that the test agents serf health check has been
	// registered before the rest of the tests run.
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	newTestRequest := func(t *testing.T, path string) (*http.Request, *httptest.ResponseRecorder) {
		req, err := http.NewRequest("GET", path, nil)
		require.NoError(t, err)
		return req, httptest.NewRecorder()
	}

	getServiceIDs := func(v interface{}) []structs.ServiceID {
		var actual []structs.ServiceID

		switch services := v.(type) {
		case []*ServiceListingSummary:
			for _, svc := range services {
				actual = append(actual, structs.NewServiceID(svc.Name, &svc.EnterpriseMeta))
			}
		case []*structs.NodeService:
			for _, svc := range services {
				actual = append(actual, svc.CompoundServiceID())
			}
		default:
			t.Fatalf("unexpected request type %T", v)
		}

		return actual
	}

	// getNode pulls a single node out of the provided info map; this is NOT
	// checking partitions since the test data already uses cross-partition
	// unique names for simplicity
	getNode := func(nodes []*structs.NodeInfo, name string) *structs.NodeInfo {
		for _, node := range nodes {
			if node.Node == name {
				return node
			}
		}
		return nil
	}

	// keepInNamespace filters ServiceIDs and retains just the ones in the specified namespace
	keepInNamespace := func(services []structs.ServiceID, ns string) []structs.ServiceID {
		var out []structs.ServiceID
		for _, svc := range services {
			if svc.NamespaceOrDefault() == ns {
				out = append(out, svc)
			}
		}
		return out
	}

	expectedPartitionTestInfo := map[string]struct {
		Nodes    map[string][]structs.ServiceID
		Services []structs.ServiceID
	}{
		"default": {
			Nodes: map[string][]structs.ServiceID{
				"test-node": {
					structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
					structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
					structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
					structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "bar"}),
				},
				a.Config.NodeName: {
					structs.NewServiceID(structs.ConsulServiceID, nil),
				},
			},
			Services: []structs.ServiceID{
				structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
				structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
				structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
				structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "bar"}),
				structs.NewServiceID("consul", nil),
			},
		},
		"a": {
			Nodes: map[string][]structs.ServiceID{
				"test-node-two": {
					structs.NewServiceID("billing", &structs.EnterpriseMeta{Namespace: "foo", Partition: "a"}),
					structs.NewServiceID("login", &structs.EnterpriseMeta{Namespace: "bar", Partition: "a"}),
				},
			},
			Services: []structs.ServiceID{
				structs.NewServiceID("billing", &structs.EnterpriseMeta{Namespace: "foo", Partition: "a"}),
				structs.NewServiceID("login", &structs.EnterpriseMeta{Namespace: "bar", Partition: "a"}),
			},
		},
	}

	for partition, testInfo := range expectedPartitionTestInfo {
		t.Run(partition+" partition", func(t *testing.T) {
			t.Run("node-dump", func(t *testing.T) {
				req, resp := newTestRequest(t, "/v1/internal/ui/nodes")
				addQueryParam(req, "partition", partition)
				addQueryParam(req, "ns", "foo")

				raw, err := a.srv.UINodes(resp, req)
				require.NoError(t, err)

				nodes, ok := raw.(structs.NodeDump)
				require.True(t, ok)
				require.Len(t, nodes, len(testInfo.Nodes))

				// Check that all of the expected nodes are present.
				for nodeName, expectedServices := range testInfo.Nodes {
					gotNode := getNode(nodes, nodeName)
					require.NotNil(t, gotNode)

					expected := keepInNamespace(expectedServices, "foo")

					require.Len(t, gotNode.Services, len(expected))

					actual := getServiceIDs(gotNode.Services)
					require.ElementsMatch(t, expected, actual)
				}
			})

			t.Run("node-dump-multi-ns", func(t *testing.T) {
				req, resp := newTestRequest(t, "/v1/internal/ui/nodes")
				addQueryParam(req, "partition", partition)
				addQueryParam(req, "ns", "*")

				raw, err := a.srv.UINodes(resp, req)
				require.NoError(t, err)

				nodes, ok := raw.(structs.NodeDump)
				require.True(t, ok)
				require.Len(t, nodes, len(testInfo.Nodes))

				for nodeName, expectedServices := range testInfo.Nodes {
					gotNode := getNode(nodes, nodeName)
					require.NotNil(t, gotNode)

					require.Len(t, gotNode.Services, len(expectedServices))

					actual := getServiceIDs(gotNode.Services)
					require.ElementsMatch(t, expectedServices, actual)
				}
			})

			// Test the node info endpoint.
			for nodeName, expectedServices := range testInfo.Nodes {
				t.Run("node "+nodeName, func(t *testing.T) {
					if partition != "default" {
						t.Run("node-info-without-request-parameter", func(t *testing.T) {
							req, resp := newTestRequest(t, "/v1/internal/ui/node/"+nodeName)
							addQueryParam(req, "ns", "foo")

							raw, err := a.srv.UINodeInfo(resp, req)
							require.NoError(t, err)

							_, ok := raw.(*structs.NodeInfo)
							require.False(t, ok)
						})

						t.Run("node-info-multi-ns-without-request-parameter", func(t *testing.T) {
							req, resp := newTestRequest(t, "/v1/internal/ui/node/"+nodeName)
							addQueryParam(req, "ns", "*")

							raw, err := a.srv.UINodeInfo(resp, req)
							require.NoError(t, err)

							_, ok := raw.(*structs.NodeInfo)
							require.False(t, ok)
						})
					}

					t.Run("node-info", func(t *testing.T) {
						req, resp := newTestRequest(t, "/v1/internal/ui/node/"+nodeName)
						addQueryParam(req, "partition", partition)
						addQueryParam(req, "ns", "foo")

						raw, err := a.srv.UINodeInfo(resp, req)
						require.NoError(t, err)

						info, ok := raw.(*structs.NodeInfo)
						require.True(t, ok)

						require.Equal(t, partition, info.Partition)
						require.Equal(t, nodeName, info.Node)

						expected := keepInNamespace(expectedServices, "foo")

						require.Len(t, info.Services, len(expected))

						actual := getServiceIDs(info.Services)
						require.ElementsMatch(t, expected, actual)
					})

					t.Run("node-info-multi-ns", func(t *testing.T) {
						req, resp := newTestRequest(t, "/v1/internal/ui/node/"+nodeName)
						addQueryParam(req, "partition", partition)
						addQueryParam(req, "ns", "*")

						raw, err := a.srv.UINodeInfo(resp, req)
						require.NoError(t, err)

						info, ok := raw.(*structs.NodeInfo)
						require.True(t, ok)

						require.Equal(t, partition, info.Partition)
						require.Equal(t, nodeName, info.Node)

						expected := expectedServices

						require.Len(t, info.Services, len(expected))

						actual := getServiceIDs(info.Services)
						require.ElementsMatch(t, expected, actual)
					})
				})
			}

			t.Run("service-dump", func(t *testing.T) {
				req, resp := newTestRequest(t, "/v1/internal/ui/services")
				addQueryParam(req, "partition", partition)
				addQueryParam(req, "ns", "foo")

				raw, err := a.srv.UIServices(resp, req)
				require.NoError(t, err)

				services, ok := raw.([]*ServiceListingSummary)
				require.True(t, ok)

				expected := keepInNamespace(testInfo.Services, "foo")
				require.Len(t, services, len(expected))

				actual := getServiceIDs(services)
				require.ElementsMatch(t, expected, actual)
			})

			t.Run("service-dump-multi-ns", func(t *testing.T) {
				req, resp := newTestRequest(t, "/v1/internal/ui/services")
				addQueryParam(req, "partition", partition)
				addQueryParam(req, "ns", "*")

				raw, err := a.srv.UIServices(resp, req)
				require.NoError(t, err)

				services, ok := raw.([]*ServiceListingSummary)
				require.True(t, ok)

				expected := testInfo.Services
				require.Len(t, services, len(expected))

				actual := getServiceIDs(services)
				require.ElementsMatch(t, expected, actual)
			})
		})
	}
}

func TestUIEndpoint_MetricsProxy_ACLDeny_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	var (
		lastHeadersSent atomic.Value
		backendCalled   atomic.Value
	)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backendCalled.Store(true)
		lastHeadersSent.Store(r.Header)
		if r.URL.Path == "/some/prefix/ok" {
			w.Write([]byte("OK"))
			return
		}
		http.Error(w, "not found on backend", http.StatusNotFound)
	}))
	t.Cleanup(func() { backend.Close() })

	backendURL := backend.URL + "/some/prefix"

	a := NewTestAgent(t, TestACLConfig()+fmt.Sprintf(`
		ui_config {
			enabled = true
			metrics_proxy {
				base_url = %q
			}
		}
		http_config {
			response_headers {
				"Access-Control-Allow-Origin" = "*"
			}
		}
	`, backendURL))

	h := a.srv.handler(true)

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	const endpointPath = "/v1/internal/ui/metrics-proxy"

	// create some ACL things
	for name, rules := range map[string]string{
		"one-service":               `service "foo" { policy = "read" }`,
		"all-services-oss":          `service_prefix "" { policy = "read" }`, // insufficient in ENT
		"all-services-ent":          `namespace_prefix "" { service_prefix "" { policy = "read" } }`,
		"all-services-partition":    `partition_prefix "" { namespace_prefix "" { service_prefix "" { policy = "read" } } }`,
		"all-services-defaultap":    `partition "default" { namespace_prefix "" { service_prefix "" { policy = "read" } } }`,
		"all-services-nondefaultap": `partition "east" { namespace_prefix "" { service_prefix "" { policy = "read" } } }`,
		"one-node":                  `node "bar" { policy = "read" }`,
		"all-nodes-oss":             `node_prefix "" { policy = "read" }`, // insufficient in ENT
		"all-nodes-ent":             `namespace_prefix "" { node_prefix "" { policy = "read" } }`,
		"all-nodes-partition":       `partition_prefix "" { namespace_prefix "" { node_prefix "" { policy = "read" } } }`,
		"all-nodes-defaultap":       `partition "default" { namespace_prefix "" { node_prefix "" { policy = "read" } } }`,
		"all-nodes-nondefaultap":    `partition "east" { namespace_prefix "" { node_prefix "" { policy = "read" } } }`,
	} {
		req := structs.ACLPolicySetRequest{
			Policy: structs.ACLPolicy{
				Name:  name,
				Rules: rules,
			},
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		var policy structs.ACLPolicy
		require.NoError(t, a.RPC("ACL.PolicySet", &req, &policy))
	}

	makeToken := func(t *testing.T, policyNames []string) string {
		req := structs.ACLTokenSetRequest{
			ACLToken:     structs.ACLToken{},
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: "root"},
		}
		for _, name := range policyNames {
			req.ACLToken.Policies = append(req.ACLToken.Policies, structs.ACLTokenPolicyLink{Name: name})
		}
		require.Len(t, req.ACLToken.Policies, len(policyNames))

		var token structs.ACLToken
		require.NoError(t, a.RPC("ACL.TokenSet", &req, &token))
		return token.SecretID
	}

	type testcase struct {
		name     string
		token    string
		policies []string
		expect   int
	}

	for _, tc := range []testcase{
		{name: "no token", token: "", expect: http.StatusForbidden},
		{name: "root token", token: "root", expect: http.StatusOK},
		//
		{name: "one node", policies: []string{"one-node"}, expect: http.StatusForbidden},
		{name: "all nodes OSS", policies: []string{"all-nodes-oss"}, expect: http.StatusForbidden},
		{name: "all nodes ENT", policies: []string{"all-nodes-ent"}, expect: http.StatusForbidden},
		//
		{name: "one service", policies: []string{"one-service"}, expect: http.StatusForbidden},
		{name: "all services OSS", policies: []string{"all-services-oss"}, expect: http.StatusForbidden},
		{name: "all services ENT", policies: []string{"all-services-ent"}, expect: http.StatusForbidden},
		//
		{name: "one service one node", policies: []string{"one-service", "one-node"}, expect: http.StatusForbidden},
		{name: "all services OSS one node", policies: []string{"all-services-oss", "one-node"}, expect: http.StatusForbidden},
		{name: "all services ENT one node", policies: []string{"all-services-ent", "one-node"}, expect: http.StatusForbidden},
		//
		{name: "one service all nodes OSS", policies: []string{"one-service", "all-nodes-oss"}, expect: http.StatusForbidden},
		{name: "all services OSS all nodes OSS", policies: []string{"all-services-oss", "all-nodes-oss"}, expect: http.StatusForbidden},
		{name: "all services ENT all nodes OSS", policies: []string{"all-services-ent", "all-nodes-oss"}, expect: http.StatusForbidden},
		//
		{name: "one service all nodes ENT", policies: []string{"one-service", "all-nodes-ent"}, expect: http.StatusForbidden},
		{name: "all services OSS all nodes ENT", policies: []string{"all-services-oss", "all-nodes-ent"}, expect: http.StatusForbidden},
		{name: "all services ENT all nodes ENT", policies: []string{"all-services-ent", "all-nodes-ent"}, expect: http.StatusOK},
		// partitions cases
		{name: "all services and all nodes with partition prefix", policies: []string{"all-services-partition", "all-nodes-partition"}, expect: http.StatusOK},
		{name: "all services with partition prefix all nodes with nondefault partition", policies: []string{"all-services-partition", "all-nodes-nondefaultap"}, expect: http.StatusForbidden},
		{name: "all services with nondefault partition all nodes with partition prefix", policies: []string{"all-services-nondefaultap", "all-nodes-partition"}, expect: http.StatusForbidden},
		// TODO: should not pass replace http.StatusOK -> http.StatusForbidden
		{name: "all services with default partition all nodes with partition prefix", policies: []string{"all-services-defaultap", "all-nodes-partition"}, expect: http.StatusOK},
		{name: "all services with partition prefix all nodes with default partition", policies: []string{"all-services-partition", "all-nodes-defaultap"}, expect: http.StatusOK},
		{name: "all services and all nodes with default partition", policies: []string{"all-services-defaultap", "all-nodes-defaultap"}, expect: http.StatusOK},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if tc.token == "" {
				tc.token = makeToken(t, tc.policies)
			}

			t.Run("via query param should not work", func(t *testing.T) {
				req := httptest.NewRequest("GET", endpointPath+"/ok?token="+tc.token, nil)
				resp := httptest.NewRecorder()
				backendCalled.Store(false)
				h.ServeHTTP(resp, req)
				require.Equal(t, http.StatusForbidden, resp.Code)

				require.False(t, backendCalled.Load().(bool))
			})

			for _, headerName := range []string{"x-consul-token", "authorization"} {
				headerVal := tc.token
				if headerName == "authorization" {
					headerVal = "bearer " + tc.token
				}

				t.Run("via header "+headerName, func(t *testing.T) {
					req := httptest.NewRequest("GET", endpointPath+"/ok", nil)
					req.Header.Set(headerName, headerVal)
					resp := httptest.NewRecorder()
					backendCalled.Store(false)
					h.ServeHTTP(resp, req)
					require.Equal(t, tc.expect, resp.Code)

					headersSent, _ := lastHeadersSent.Load().(http.Header)
					if tc.expect == http.StatusOK {
						require.True(t, backendCalled.Load().(bool))
						// Ensure we didn't accidentally ship our consul token to the proxy.
						require.Empty(t, headersSent.Get("X-Consul-Token"))
						require.Empty(t, headersSent.Get("Authorization"))
					} else {
						require.False(t, backendCalled.Load().(bool))
					}
				})
			}
		})
	}
}
