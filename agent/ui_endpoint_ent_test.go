//go:build consulent

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpeering"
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
					structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
					structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
					structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
					structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "bar"}),
				},
				a.Config.NodeName: {
					structs.NewServiceID(structs.ConsulServiceID, nil),
				},
			},
			Services: []structs.ServiceID{
				structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "foo"}),
				structs.NewServiceID("api", &acl.EnterpriseMeta{Namespace: "foo"}),
				structs.NewServiceID("api-sidecar-proxy", &acl.EnterpriseMeta{Namespace: "foo"}),
				structs.NewServiceID("web", &acl.EnterpriseMeta{Namespace: "bar"}),
				structs.NewServiceID("consul", nil),
			},
		},
		"a": {
			Nodes: map[string][]structs.ServiceID{
				"test-node-two": {
					structs.NewServiceID("billing", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}),
					structs.NewServiceID("login", &acl.EnterpriseMeta{Namespace: "bar", Partition: "a"}),
					structs.NewServiceID("sameness-group-service", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}),
				},
			},
			Services: []structs.ServiceID{
				structs.NewServiceID("billing", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}),
				structs.NewServiceID("login", &acl.EnterpriseMeta{Namespace: "bar", Partition: "a"}),
				structs.NewServiceID("sameness-group-service", &acl.EnterpriseMeta{Namespace: "foo", Partition: "a"}),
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

	h := a.srv.handler()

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
		require.NoError(t, a.RPC(context.Background(), "ACL.PolicySet", &req, &policy))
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
		require.NoError(t, a.RPC(context.Background(), "ACL.TokenSet", &req, &token))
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
		{name: "all services ENT all nodes ENT", policies: []string{"all-services-ent", "all-nodes-ent"}, expect: http.StatusForbidden},
		// partitions cases
		{name: "all services and all nodes with partition prefix", policies: []string{"all-services-partition", "all-nodes-partition"}, expect: http.StatusOK},
		{name: "all services with partition prefix all nodes with nondefault partition", policies: []string{"all-services-partition", "all-nodes-nondefaultap"}, expect: http.StatusForbidden},
		{name: "all services with nondefault partition all nodes with partition prefix", policies: []string{"all-services-nondefaultap", "all-nodes-partition"}, expect: http.StatusForbidden},
		{name: "all services with default partition all nodes with partition prefix", policies: []string{"all-services-defaultap", "all-nodes-partition"}, expect: http.StatusForbidden},
		{name: "all services with partition prefix all nodes with default partition", policies: []string{"all-services-partition", "all-nodes-defaultap"}, expect: http.StatusForbidden},
		{name: "all services and all nodes with default partition", policies: []string{"all-services-defaultap", "all-nodes-defaultap"}, expect: http.StatusForbidden},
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

func TestUIExportedServices_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// Given tenancies east/ns1, east/ns2, west/ns1
	// east and west are both peered to peer-alpha
	// only east is peered to peer-beta
	// If I query east/peer-alpha, I should see services in east
	// If I query west/peer-alpha, I should see services in west
	// If I query east/peer-beta, I should see services in east
	// If I query west/peer-beta, I should see no services

	// START SETUP

	t.Parallel()
	a := StartTestAgent(t, TestAgent{Overrides: `peering = { test_allow_peer_registrations = true }`})
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// insert east/ns1, east/ns2, west/ns1
	insertTestPartition(t, a, "east")
	insertTestPartition(t, a, "west")
	_, err := upsertTestNamespaceInPartition(a.RPC, "", "dc1", "ns1", "east", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespaceInPartition(a.RPC, "", "dc1", "ns2", "east", nil)
	require.NoError(t, err)
	_, err = upsertTestNamespaceInPartition(a.RPC, "", "dc1", "ns1", "west", nil)
	require.NoError(t, err)

	requests := []*structs.RegisterRequest{
		// register api service in east/ns1
		{
			Datacenter:     "dc1",
			Node:           "node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindTypical,
				Service: "api-east-ns1",
			},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "east",
				Namespace: "ns1",
			},
		},
		// register api service in east/ns2
		{
			Datacenter:     "dc1",
			Node:           "node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindTypical,
				Service: "api-east-ns2",
			},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "east",
				Namespace: "ns2",
			},
		},
		// register api service in west/ns1
		{
			Datacenter:     "dc1",
			Node:           "node",
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Kind:    structs.ServiceKindTypical,
				Service: "api-west-ns1",
			},
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "west",
				Namespace: "ns1",
			},
		},
	}
	for _, args := range requests {
		var out struct{}
		require.NoError(t, a.RPC(context.Background(), "Catalog.Register", args, &out))
	}

	// write "peer-alpha" for both east and west
	// write "peer-beta" for east only
	{
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		peerings := []*pbpeering.GenerateTokenRequest{
			{
				Partition: "east",
				PeerName:  "peer-alpha",
			},
			{
				Partition: "west",
				PeerName:  "peer-alpha",
			},
			{
				Partition: "east",
				PeerName:  "peer-beta",
			},
		}
		for _, req := range peerings {
			_, err := a.rpcClientPeering.GenerateToken(ctx, req)
			require.NoError(t, err)
		}
	}

	// Export all east services to peer-alpha but only n1 services to peer-beta
	{
		args := &structs.ExportedServicesConfigEntry{
			Name: "east",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "east",
			},
			Services: []structs.ExportedService{
				{
					Name:      "*",
					Namespace: "*",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "peer-alpha",
						},
					},
				},
				{
					Name:      "*",
					Namespace: "ns1",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "peer-beta",
						},
					},
				},
			},
		}
		req := structs.ConfigEntryRequest{
			Op:         structs.ConfigEntryUpsert,
			Datacenter: "dc1",
			Entry:      args,
		}
		var configOutput bool
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &req, &configOutput))
		require.True(t, configOutput)
	}

	// Export all west services to peer-alpha
	{
		args := &structs.ExportedServicesConfigEntry{
			Name: "west",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "west",
			},
			Services: []structs.ExportedService{
				{
					Name:      "*",
					Namespace: "*",
					Consumers: []structs.ServiceConsumer{
						{
							Peer: "peer-alpha",
						},
					},
				},
			},
		}
		req := structs.ConfigEntryRequest{
			Op:         structs.ConfigEntryUpsert,
			Datacenter: "dc1",
			Entry:      args,
		}
		var configOutput bool
		require.NoError(t, a.RPC(context.Background(), "ConfigEntry.Apply", &req, &configOutput))
		require.True(t, configOutput)
	}

	// STOP SETUP

	type testcase struct {
		query  string
		expect []*ServiceListingSummary
	}
	tcs := map[string]testcase{
		"east exports all services to peer-alpha": {
			query: "?partition=east&peer=peer-alpha",
			expect: []*ServiceListingSummary{
				{
					ServiceSummary: ServiceSummary{
						Kind:       structs.ServiceKindTypical,
						Name:       "api-east-ns1",
						Datacenter: "dc1",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "ns1",
							Partition: "east",
						},
					},
				},
				{
					ServiceSummary: ServiceSummary{
						Kind:       structs.ServiceKindTypical,
						Name:       "api-east-ns2",
						Datacenter: "dc1",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "ns2",
							Partition: "east",
						},
					},
				},
			},
		},
		"east exports ns1 services to peer-beta": {
			query: "?partition=east&peer=peer-beta",
			expect: []*ServiceListingSummary{
				{
					ServiceSummary: ServiceSummary{
						Kind:       structs.ServiceKindTypical,
						Name:       "api-east-ns1",
						Datacenter: "dc1",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "ns1",
							Partition: "east",
						},
					},
				},
			},
		},
		"west exports one service to peer-alpha": {
			query: "?partition=west&peer=peer-alpha",
			expect: []*ServiceListingSummary{
				{
					ServiceSummary: ServiceSummary{
						Kind:       structs.ServiceKindTypical,
						Name:       "api-west-ns1",
						Datacenter: "dc1",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "ns1",
							Partition: "west",
						},
					},
				},
			},
		},
		"west exports no services to peer-beta": {
			query:  "?partition=west&peer=peer-beta",
			expect: []*ServiceListingSummary{},
		},
	}

	for name, tc := range tcs {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "/v1/internal/ui/exported-services"+tc.query, nil)
			resp := httptest.NewRecorder()
			a.srv.h.ServeHTTP(resp, req)
			require.Equal(t, http.StatusOK, resp.Code)

			decoder := json.NewDecoder(resp.Body)
			var summary []*ServiceListingSummary
			require.NoError(t, decoder.Decode(&summary))
			assertIndex(t, resp)

			require.Len(t, summary, len(tc.expect))

			// internal accounting that users don't see can be blown away
			for _, sum := range summary {
				sum.transparentProxySet = false
				sum.externalSourceSet = nil
				sum.checks = nil
			}
			require.Equal(t, tc.expect, summary)

		})
	}
}
