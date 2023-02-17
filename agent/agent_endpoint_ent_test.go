//go:build consulent
// +build consulent

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func TestAgent_Enterprise_InferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	policy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultInitialManagementToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Rules = `service_prefix "" { policy = "write" }`
		policy.Namespace = "foo"
	})
	require.NoError(t, err)

	tok, err := upsertTestToken(a.RPC, TestDefaultInitialManagementToken, "dc1", func(tok *structs.ACLToken) {
		tok.Policies = []structs.ACLTokenPolicyLink{
			{ID: policy.ID},
		}
		tok.Namespace = "foo"
	})
	require.NoError(t, err)

	newRequest := func(t *testing.T, method string, url string, payload io.Reader) (*http.Request, *httptest.ResponseRecorder) {
		req, err := http.NewRequest(method, url, payload)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tok.SecretID)
		resp := httptest.NewRecorder()
		return req, resp
	}

	svcRegistered := t.Run("AgentRegisterService", func(t *testing.T) {
		registration := api.AgentServiceRegistration{
			ID:   "my-service",
			Name: "my-service",
			Port: 1234,
		}

		req, resp := newRequest(t, "PUT", "/v1/agent/service/register", jsonBody(&registration))
		_, err := a.srv.AgentRegisterService(resp, req)
		require.NoError(t, err)
		require.NotNil(t, a.State.Service(structs.NewServiceID("my-service", &fooMeta)))
	})

	// future tests will require that this ran properly
	checkRegistered := t.Run("AgentRegisterCheck", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "AgentRegisterService subtest failed")
		}
		registration := api.AgentCheckRegistration{
			ID:        "my-service:ttl",
			Name:      "my-service:ttl",
			ServiceID: "my-service",
			AgentServiceCheck: api.AgentServiceCheck{
				TTL:    "30s",
				Status: "passing",
			},
		}

		req, resp := newRequest(t, "PUT", "/v1/agent/check/register", jsonBody(&registration))
		_, err := a.srv.AgentRegisterCheck(resp, req)
		require.NoError(t, err)
		require.NotNil(t, a.State.Check(structs.NewCheckID("my-service:ttl", &fooMeta)))
	})

	t.Run("AgentServices", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "AgentRegisterService subtest failed")
		}
		req, _ := newRequest(t, "GET", "/v1/agent/services", nil)
		obj, err := a.srv.AgentServices(nil, req)
		require.NoError(t, err)
		val, ok := obj.(map[string]*api.AgentService)
		require.True(t, ok, "value not a map[string]*api.AgentService but is %T", obj)
		require.Len(t, val, 1)
		require.Contains(t, val, "my-service")
		require.Equal(t, "foo", val["my-service"].Namespace)
	})

	t.Run("AgentService", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "AgentRegisterService subtest failed")
		}
		req, resp := newRequest(t, "GET", "/v1/agent/service/my-service", nil)
		obj, err := a.srv.AgentService(resp, req)
		require.NoError(t, err)
		val, ok := obj.(*api.AgentService)
		require.True(t, ok, "value not a *api.AgentService but is %T", obj)
		require.Equal(t, "foo", val.Namespace)
	})

	t.Run("AgentChecks", func(t *testing.T) {
		if !checkRegistered {
			require.Fail(t, "AgentRegisterCheck subtest failed")
		}
		req, resp := newRequest(t, "GET", "/v1/agent/checks", nil)
		obj, err := a.srv.AgentChecks(resp, req)
		require.NoError(t, err)
		val, ok := obj.(map[types.CheckID]*structs.HealthCheck)
		require.True(t, ok, "value not a map[types.Checkid]*structs.HealthCheck but is %T", obj)
		require.Len(t, val, 1)
		require.Contains(t, val, types.CheckID("my-service:ttl"))
		require.Equal(t, "foo", val["my-service:ttl"].Namespace)
	})

	t.Run("AgentCheckFail", func(t *testing.T) {
		if !checkRegistered {
			require.Fail(t, "AgentRegisterCheck subtest failed")
		}

		req, resp := newRequest(t, "GET", "/v1/agent/check/fail/my-service:ttl", nil)
		_, err := a.srv.AgentCheckFail(resp, req)
		require.NoError(t, err)
		check := a.State.Check(structs.NewCheckID("my-service:ttl", &fooMeta))
		require.NotNil(t, check)
		require.Equal(t, "critical", check.Status)
	})

	t.Run("AgentCheckWarn", func(t *testing.T) {
		if !checkRegistered {
			require.Fail(t, "AgentRegisterCheck subtest failed")
		}

		req, resp := newRequest(t, "GET", "/v1/agent/check/warn/my-service:ttl", nil)
		_, err := a.srv.AgentCheckWarn(resp, req)
		require.NoError(t, err)
		check := a.State.Check(structs.NewCheckID("my-service:ttl", &fooMeta))
		require.NotNil(t, check)
		require.Equal(t, "warning", check.Status)
	})

	t.Run("AgentCheckPass", func(t *testing.T) {
		if !checkRegistered {
			require.Fail(t, "AgentRegisterCheck subtest failed")
		}

		req, resp := newRequest(t, "GET", "/v1/agent/check/pass/my-service:ttl", nil)
		_, err := a.srv.AgentCheckPass(resp, req)
		require.NoError(t, err)
		check := a.State.Check(structs.NewCheckID("my-service:ttl", &fooMeta))
		require.NotNil(t, check)
		require.Equal(t, "passing", check.Status)
	})

	t.Run("AgentCheckUpdate", func(t *testing.T) {
		if !checkRegistered {
			require.Fail(t, "AgentRegisterCheck subtest failed")
		}

		req, resp := newRequest(t, "PUT", "/v1/agent/check/update/my-service:ttl", strings.NewReader(`{"Status": "warning"}`))
		_, err := a.srv.AgentCheckUpdate(resp, req)
		require.NoError(t, err)
		check := a.State.Check(structs.NewCheckID("my-service:ttl", &fooMeta))
		require.NotNil(t, check)
		require.Equal(t, "warning", check.Status)
	})

	t.Run("AgentServiceMaintenance", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "AgentRegisterService subtest failed")
		}

		req, resp := newRequest(t, "PUT", "/v1/agent/service/maintenance/my-service?enable=true", nil)
		_, err := a.srv.AgentServiceMaintenance(resp, req)
		require.NoError(t, err)
		result := resp.Result()
		body, _ := io.ReadAll(result.Body)
		require.Equal(t, 200, result.StatusCode, string(body))
		require.NotNil(t, a.State.Check(serviceMaintCheckID(structs.NewServiceID("my-service", &fooMeta))))
	})

	t.Run("AgentDeregisterCheck", func(t *testing.T) {
		if !checkRegistered {
			require.Fail(t, "AgentRegisterCheck subtest failed")
		}

		req, resp := newRequest(t, "PUT", "/v1/agent/check/deregister/my-service:ttl", nil)
		_, err := a.srv.AgentDeregisterCheck(resp, req)
		require.NoError(t, err)
		require.Nil(t, a.State.Check(structs.NewCheckID("my-service:ttl", &fooMeta)))
	})

	t.Run("AgentDeregisterService", func(t *testing.T) {
		if !svcRegistered {
			require.Fail(t, "AgentRegisterService subtest failed")
		}

		req, resp := newRequest(t, "PUT", "/v1/agent/service/deregister/my-service", nil)
		_, err := a.srv.AgentDeregisterService(resp, req)
		require.NoError(t, err)
		require.Nil(t, a.State.Service(structs.NewServiceID("my-service", &fooMeta)))
	})
}

func TestAgent_Enterprise_Services(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	// Insert some services to read
	{
		fooWeb := &structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		fooApi := &structs.NodeService{
			Service:        "api",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		require.NoError(t, defaultAgent.State.AddServiceWithChecks(fooWeb, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, defaultAgent.State.AddServiceWithChecks(fooApi, nil, TestDefaultInitialManagementToken, false))

		ap1Web := &structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
		}
		ap1Api := &structs.NodeService{
			Service:        "api",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
		}
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(ap1Web, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(ap1Api, nil, TestDefaultInitialManagementToken, false))

		ap1FooWeb := &structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"},
		}
		ap1FooApi := &structs.NodeService{
			Service:        "api",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"},
		}
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(ap1FooWeb, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(ap1FooApi, nil, TestDefaultInitialManagementToken, false))
	}

	webReadFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service "web" { policy = "read" } } }`)
	require.NoError(t, err)
	webReadAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service "web" { policy = "read" } }`)
	require.NoError(t, err)

	// END SETUP

	type testcase struct {
		name          string
		token, ap, ns string
		agent         *TestAgent
		applyAgentAp  bool
		expectCode    int
		expectIds     []string
		expectErr     string
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req, err := http.NewRequest("GET", "/v1/agent/services", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tc.token)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" && !tc.applyAgentAp {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)
		require.Equalf(t, tc.expectCode, resp.Code, "err: %s", resp.Body.String())
		if tc.expectCode != http.StatusOK {
			if tc.expectErr != "" {
				require.Contains(t, resp.Body.String(), tc.expectErr)
			}
			return // skip comparison below
		}

		decoder := json.NewDecoder(resp.Body)
		var svcs map[string]*api.AgentService
		err = decoder.Decode(&svcs)
		require.NoError(t, err)

		require.Len(t, svcs, len(tc.expectIds))
		for _, id := range tc.expectIds {
			// Ensure tc.expect exists
			svc, exists := svcs[id]
			require.Truef(t, exists, "expected %q to exist", id)

			// Check that partition and namespace are equal to the request (or defaulted if blank)
			if tc.ap == "" {
				tc.ap = acl.DefaultPartitionName
			}
			if tc.ns == "" {
				tc.ns = acl.DefaultNamespaceName
			}
			require.Equalf(t, tc.ap, svc.Partition, "%q has wrong partition", id)
			require.Equalf(t, tc.ns, svc.Namespace, "%q has wrong namespace", id)
		}
	}
	tcs := []testcase{
		{
			name:       "wildcard namespace fails",
			token:      TestDefaultInitialManagementToken,
			ns:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "wildcard partition fails",
			token:      TestDefaultInitialManagementToken,
			ap:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "default agent in default namespace with initial management token",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expectIds:  []string{},
		},
		{
			name:       "default agent in foo namespace with initial management token",
			token:      TestDefaultInitialManagementToken,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expectIds:  []string{"web", "api"},
		},
		{
			name:       "default agent in foo namespace with foo-web token",
			token:      webReadFoo.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expectIds:  []string{"web"},
		},
		{
			name:       "default agent in foo namespace with bar-web token",
			token:      webReadBar.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expectIds:  []string{},
		},
		{
			name:       "default agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "ap1 agent with initial management token in defaulted ns and ap",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			ap:         "default",
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "default" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expectIds:  []string{"web", "api"},
		},
		{
			name:         "ap1 agent with initial management token in ap1 and defaulting partition to agent's partition",
			token:        TestDefaultInitialManagementToken,
			ap:           "ap1",
			applyAgentAp: true,
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
			expectIds:    []string{"web", "api"},
		},
		{
			name:       "ap1 agent with ap1-web:read token in ap1 ",
			token:      webReadAp1.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expectIds:  []string{"web"},
		},
		{
			name:         "ap1 agent with ap1-web:read token in ap1 and defaulting partition to agent's partition",
			token:        webReadAp1.SecretID,
			ap:           "ap1",
			applyAgentAp: true,
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
			expectIds:    []string{"web"},
		},
		{
			name:       "ap1 agent with ap2-web:read token in ap1",
			token:      webReadAp2.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expectIds:  []string{},
		},
		{
			name:       "ap1 agent with ap1-web:read token in ap1 foo",
			token:      webReadAp1.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expectIds:  []string{},
		},
		{
			name:       "ap1 agent with ap1-foo-web:read token in ap1 foo",
			token:      webReadAp1Foo.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expectIds:  []string{"web"},
		},
		{
			name:       "ap1 agent with initial management token in ap1 foo",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expectIds:  []string{"web", "api"},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_Service(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	defaultAgent := NewTestAgent(t, TestACLConfigWithParams(nil)+`
	services {
		name = "web"
		port = 8181
		namespace = "foo"
	}
	services {
		name = "web"
		port = 8182
		namespace = "bar"
	}
	services {
		name = "api"
		port = 8183
		namespace = "bar"
	}
	`)
	testrpc.WaitForTestAgent(t, defaultAgent.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))
	testrpc.WaitForLeader(t, defaultAgent.RPC, "dc1")

	// insert partitions
	_, err := upsertTestPartition(defaultAgent.rpcClientPartitions, TestDefaultInitialManagementToken, "ap1", nil)
	require.NoError(t, err)
	_, err = upsertTestPartition(defaultAgent.rpcClientPartitions, TestDefaultInitialManagementToken, "ap2", nil)
	require.NoError(t, err)

	// need to wait until server spins up the partitioned serf instance
	retry.Run(t, func(r *retry.R) {
		parts, err := defaultAgent.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, parts, 3)
	})

	ap1Agent := NewTestAgent(t, fmt.Sprintf(`
			server = false
			bootstrap = false
			partition = "ap1"
			acl {
				enabled = true
				default_policy = "deny"
				tokens {
					agent_recovery = "%s"
				}
			}
			services {
				name = "web"
				port = 8184
				partition = "ap1"
			}
 		`, TestDefaultAgentRecoveryToken))
	part1AgentLAN := fmt.Sprintf("127.0.0.1:%d", ap1Agent.Config.SerfPortLAN)
	_, err = defaultAgent.JoinLAN([]string{part1AgentLAN}, &acl.EnterpriseMeta{Partition: "ap1"})
	require.NoError(t, err)
	testrpc.WaitForLeader(t, ap1Agent.RPC, "dc1")

	webReadFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	svcReadBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service "api" { policy = "read" }  service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service "web" { policy = "read" } }`)
	require.NoError(t, err)

	// END SETUP

	type testcase struct {
		name                          string
		url, token, ap, ns            string
		agent                         *TestAgent
		expectCode                    int
		expectErr                     string
		expectSvc, expectNs, expectAp string
		expectPort                    int
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()
		// get the web service from ns foo
		req, err := http.NewRequest("GET", tc.url, nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tc.token)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)
		require.Equalf(t, tc.expectCode, resp.Code, "err: %s", resp.Body.String())
		if tc.expectCode != http.StatusOK {
			if tc.expectErr != "" {
				require.Contains(t, resp.Body.String(), tc.expectErr)
			}
			return // skip comparison below
		}

		decoder := json.NewDecoder(resp.Body)
		var svc api.AgentService
		err = decoder.Decode(&svc)
		require.NoError(t, err)
		require.Equal(t, tc.expectSvc, svc.Service)
		require.Equal(t, tc.expectPort, svc.Port)
		if tc.expectNs != "" {
			require.Equal(t, tc.expectNs, svc.Namespace)
		}
		if tc.expectAp != "" {
			require.Equal(t, tc.expectAp, svc.Partition)
		}
	}

	tcs := []testcase{
		{
			name:       "get web service from ns foo",
			url:        "/v1/agent/service/web?ns=foo",
			agent:      defaultAgent,
			token:      webReadFoo.SecretID,
			expectCode: http.StatusOK,
			expectSvc:  "web",
			expectNs:   "foo",
			expectPort: 8181,
		},
		{
			name:       "attempt to get the api service from ns foo - 404 as its in ns bar",
			url:        "/v1/agent/service/api?ns=foo",
			agent:      defaultAgent,
			token:      TestDefaultInitialManagementToken,
			expectCode: http.StatusNotFound,
		},
		{
			name:       "attempt to get the web service from ns bar with a token to read from ns foo",
			url:        "/v1/agent/service/api?ns=bar",
			agent:      defaultAgent,
			token:      webReadFoo.SecretID,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "retrieve the web service from ns bar with the right token",
			url:        "/v1/agent/service/web?ns=bar",
			agent:      defaultAgent,
			token:      svcReadBar.SecretID,
			expectCode: http.StatusOK,
			expectSvc:  "web",
			expectNs:   "bar",
			expectPort: 8182,
		},
		{
			name:       "get the api service from the bar ns with the right token",
			url:        "/v1/agent/service/api?ns=bar",
			agent:      defaultAgent,
			token:      svcReadBar.SecretID,
			expectCode: http.StatusOK,
			expectSvc:  "api",
			expectNs:   "bar",
			expectPort: 8183,
		},
		{
			name:       "wildcard namespace fails",
			url:        "/v1/agent/service/api?ns=*",
			agent:      defaultAgent,
			token:      svcReadBar.SecretID,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "ap1 agent can read ap1/web",
			url:        "/v1/agent/service/web?partition=ap1",
			agent:      ap1Agent,
			token:      webReadAp1.SecretID,
			expectCode: http.StatusOK,
			expectSvc:  "web",
			expectPort: 8184,
		},
		{
			name:       "ap1 agent can read ap1/web with defaulting partition",
			url:        "/v1/agent/service/web",
			agent:      ap1Agent,
			token:      webReadAp1.SecretID,
			expectCode: http.StatusOK,
			expectSvc:  "web",
			expectPort: 8184,
		},
		{
			name:       "ap1 agent can read ap1/web with initial management token",
			url:        "/v1/agent/service/web?partition=ap1",
			agent:      ap1Agent,
			token:      TestDefaultInitialManagementToken,
			expectCode: http.StatusOK,
			expectSvc:  "web",
			expectPort: 8184,
		},
		{
			name:       "ap1 agent cannot read default/web",
			url:        "/v1/agent/service/web?partition=default",
			agent:      ap1Agent,
			token:      TestDefaultInitialManagementToken,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "default" which does not match agent partition "ap1"`,
		},
		{
			name:       "default agent cannot read ap1/web",
			url:        "/v1/agent/service/web?partition=ap1",
			agent:      defaultAgent,
			token:      TestDefaultInitialManagementToken,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "wildcard partition fails",
			url:        "/v1/agent/service/web?partition=*",
			agent:      defaultAgent,
			token:      TestDefaultInitialManagementToken,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "ap1 agent cannot read ap1/web with ap2 token",
			url:        "/v1/agent/service/web?partition=ap1",
			agent:      ap1Agent,
			token:      webReadAp2.SecretID,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_RegisterService(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// START SETUP

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	svcWriteFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service_prefix "web" { policy = "write" } } }`)
	require.NoError(t, err)
	svcWriteAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	type testcase struct {
		name         string
		ns, ap       string
		applyAgentAp bool
		token        string
		agent        *TestAgent
		expectCode   int
		expectErr    string
	}
	run := func(t *testing.T, tc testcase) {
		entMeta := &acl.EnterpriseMeta{Partition: tc.ap, Namespace: tc.ns}

		webID := structs.NewServiceID("web", entMeta)
		sidecarID := structs.NewServiceID("web-sidecar-proxy", entMeta)
		checkID := structs.NewCheckID("web:health", entMeta)
		// sanity check that these don't exist as side-effects from previous tests
		{
			svc := tc.agent.State.Service(webID)
			require.Nil(t, svc)
			sc := tc.agent.State.Service(sidecarID)
			require.Nil(t, sc)
			chk := tc.agent.State.Check(checkID)
			require.Nil(t, chk)
		}

		svcReg := api.AgentServiceRegistration{
			Name: "web",
			Port: 1234,
			Connect: &api.AgentServiceConnect{
				SidecarService: &api.AgentServiceRegistration{},
			},
			Check: &api.AgentServiceCheck{
				CheckID: "web:health",
				Name:    "web:health",
				TTL:     "30s",
			},
		}

		req, err := http.NewRequest("PUT", "/v1/agent/service/register", jsonBody(svcReg))
		require.NoError(t, err)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" && !tc.applyAgentAp {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		req.Header.Add("X-Consul-Token", tc.token)

		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)

		require.Equalf(t, tc.expectCode, resp.Code, "err: %v", resp.Body.String())
		if tc.expectErr != "" {
			require.Contains(t, resp.Body.String(), tc.expectErr)
			return
		}
		t.Cleanup(func() {
			// avoid side effects for other tests by removing the service
			req, err = http.NewRequest("PUT", "/v1/agent/service/deregister/web", nil)
			require.NoError(t, err)
			if tc.ns != "" {
				req.Header.Add("X-Consul-Namespace", tc.ns)
			}
			if tc.ap != "" {
				req.Header.Add("X-Consul-Partition", tc.ap)
			}
			req.Header.Add("X-Consul-Token", tc.token)
			resp = httptest.NewRecorder()
			tc.agent.srv.h.ServeHTTP(resp, req)
			require.Equal(t, http.StatusOK, resp.Code)
		})

		// Currently, our API doesn't return anything
		require.Empty(t, resp.Body.String())

		if tc.ns == "" {
			tc.ns = acl.DefaultNamespaceName
		}
		if tc.ap == "" {
			tc.ap = acl.DefaultPartitionName
		}

		// Check service is in state store
		svc := tc.agent.State.Service(webID)
		require.NotNil(t, svc)
		require.Equal(t, tc.ns, svc.Namespace)
		require.Equal(t, tc.ap, svc.Partition)
		require.Equal(t, "web", svc.ID)

		// now check that the sidecar was registered
		sc := tc.agent.State.Service(sidecarID)
		require.NotNil(t, sc)
		require.Equal(t, tc.ns, sc.Namespace)
		require.Equal(t, tc.ap, sc.Partition)
		require.Equal(t, "web-sidecar-proxy", sc.ID)

		// verify that the check was registered and in the correct namespace/partition
		chk := tc.agent.State.Check(checkID)
		require.NotNil(t, chk)
		require.Equal(t, tc.ns, chk.Namespace)
		require.Equal(t, tc.ap, chk.Partition)
		require.Equal(t, types.CheckID("web:health"), chk.CheckID)
		require.Equal(t, "web", chk.ServiceID)

		// Check that no other services were registered
		require.Len(t, tc.agent.State.AllServices(), 2)
	}
	tcs := []testcase{
		{
			name:       "wildcard ns fails",
			ns:         "*",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "wildcard partition fails",
			ap:         "*",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "default agent with initial management token in foo",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with foo token in foo",
			ns:         "foo",
			token:      svcWriteFoo.SecretID,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with bar token in foo",
			ns:         "foo",
			token:      svcWriteBar.SecretID,
			agent:      defaultAgent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap1 token in ap1",
			ap:         "ap1",
			token:      svcWriteAp1.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:         "ap1 agent with ap1 token in ap1 and applying agent partition to service req",
			ap:           "ap1",
			applyAgentAp: true,
			token:        svcWriteAp1.SecretID,
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
		},
		{
			name:       "ap1 agent with initial management token in ap1",
			ap:         "ap1",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with initial management token in ap1",
			ap:         "ap1",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "ap1 agent with initial management token in default",
			token:      TestDefaultInitialManagementToken,
			ap:         "default",
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "default" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent with ap2 token in ap1",
			ap:         "ap1",
			token:      svcWriteAp2.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap2 token in ap2",
			ap:         "ap2",
			token:      svcWriteAp2.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap2" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent write to ap1-foo with ap1 token fails",
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 write to ap1-foo with ap1-foo token",
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1Foo.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 write to ap1-foo with initial management token",
			ap:         "ap1",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_DeregisterService(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	svcWriteFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service_prefix "web" { policy = "write" } } }`)
	require.NoError(t, err)
	svcWriteAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)

	populateServices := func() {
		svcFoo := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		svcBar := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}
		svcAp1 := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "default"},
		}
		svcAp1Foo := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"},
		}
		require.NoError(t, defaultAgent.State.AddServiceWithChecks(&svcFoo, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, defaultAgent.State.AddServiceWithChecks(&svcBar, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1, nil, svcWriteAp1.SecretID, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1Foo, nil, svcWriteAp1Foo.SecretID, false))
	}
	populateServices()

	// END SETUP

	type testcase struct {
		name         string
		ns, ap       string
		token        string
		applyAgentAp bool
		agent        *TestAgent
		expectCode   int
		expectErr    string
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()

		entMeta := &acl.EnterpriseMeta{Namespace: tc.ns, Partition: tc.ap}

		webID := structs.NewServiceID("web", entMeta)

		req, err := http.NewRequest("PUT", "/v1/agent/service/deregister/web", nil)
		require.NoError(t, err)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" && !tc.applyAgentAp {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		req.Header.Add("X-Consul-Token", tc.token)

		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)

		require.Equalf(t, tc.expectCode, resp.Code, "err: %v", resp.Body.String())
		if tc.expectErr != "" {
			require.Contains(t, resp.Body.String(), tc.expectErr)
			return
		}
		t.Cleanup(populateServices)

		// Currently, our API doesn't return anything
		require.Empty(t, resp.Body.String())

		// Check service is not in state store
		svc := tc.agent.State.Service(webID)
		require.Nil(t, svc)

		// Check that no other services were registered
		require.Len(t, tc.agent.State.AllServices(), 1)
	}
	tcs := []testcase{
		{
			name:       "wildcard ns fails",
			ns:         "*",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "wildcard partition fails",
			ap:         "*",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "default agent with initial management token in foo",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with foo token in foo",
			ns:         "foo",
			token:      svcWriteFoo.SecretID,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with bar token in foo",
			ns:         "foo",
			token:      svcWriteBar.SecretID,
			agent:      defaultAgent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap1 token in ap1",
			ap:         "ap1",
			token:      svcWriteAp1.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent with initial management token in ap1",
			ap:         "ap1",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:         "ap1 agent with initial management token in ap1 and defaulting to agent partition",
			ap:           "ap1",
			token:        TestDefaultInitialManagementToken,
			applyAgentAp: true,
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
		},
		{
			name:       "default agent with initial management token in ap1",
			ap:         "ap1",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "ap1 agent with initial management token in default",
			token:      TestDefaultInitialManagementToken,
			ap:         "default",
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "default" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent with ap2 token in ap1",
			ap:         "ap1",
			token:      svcWriteAp2.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap2 token in ap2",
			ap:         "ap2",
			token:      svcWriteAp2.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap2" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent write to ap1-foo with ap1 token fails",
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 write to ap1-foo with ap1-foo token",
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1Foo.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 write to ap1-foo with initial management token",
			ap:         "ap1",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_ServiceMaintenance(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	webWriteFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service "web" { policy = "write" } } }`)
	require.NoError(t, err)
	webWriteAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service "web" { policy = "write" } }`)
	require.NoError(t, err)

	// initialize some services
	{
		svcFoo := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		}
		svcBar := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		}
		svcAp1 := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
		}
		svcAp1Foo := structs.NodeService{
			Service:        "web",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"},
		}

		require.NoError(t, defaultAgent.State.AddServiceWithChecks(&svcFoo, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, defaultAgent.State.AddServiceWithChecks(&svcBar, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1Foo, nil, TestDefaultInitialManagementToken, false))
	}

	// END SETUP

	type testcase struct {
		name          string
		token, ap, ns string
		applyAgentAp  bool
		agent         *TestAgent
		expectCode    int
		expectErr     string
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()

		webID := structs.NewServiceID("web", &acl.EnterpriseMeta{
			Partition: tc.ap,
			Namespace: tc.ns,
		})
		checkID := serviceMaintCheckID(webID)
		chk := tc.agent.State.Check(checkID)
		require.Nil(t, chk, "Check should be nil at start of subtest.")

		req, err := http.NewRequest("PUT", "/v1/agent/service/maintenance/web?enable=true", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tc.token)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" && !tc.applyAgentAp {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}

		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)
		ok := assert.Equalf(t, tc.expectCode, resp.Code, "resp: %s", resp.Body.String())

		chk = tc.agent.State.Check(checkID)

		if tc.expectCode != http.StatusOK {
			if tc.expectErr != "" {
				require.Contains(t, resp.Body.String(), tc.expectErr)
			}
			require.Nil(t, chk)
			return
		}
		if !ok {
			return
		}

		require.NotNil(t, chk)

		// If the deregistration process fails, manually remove check to prevent side-effects
		// for later tests.
		var deregisterComplete bool
		t.Cleanup(func() {
			if deregisterComplete {
				return
			}
			if err := tc.agent.State.RemoveCheck(checkID); err != nil {
				panic("error during cleanup: " + err.Error())
			}
		})

		// verify that the check was registered and in the correct partition/namespace
		chk.Normalize()
		if tc.ap == "" {
			tc.ap = acl.DefaultPartitionName
		}
		if tc.ns == "" {
			tc.ns = acl.DefaultNamespaceName
		}
		require.Equal(t, tc.ap, chk.Partition)
		require.Equal(t, tc.ns, chk.Namespace)
		require.Equal(t, types.CheckID("_service_maintenance:web"), chk.CheckID)
		require.Equal(t, "web", chk.ServiceID)

		// bring service out of maintenance
		req, err = http.NewRequest("PUT", "/v1/agent/service/maintenance/web?enable=false", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tc.token)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		resp = httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)
		require.Equalf(t, http.StatusOK, resp.Code, "resp: %s", resp.Body.String())
		deregisterComplete = true
	}
	tcs := []testcase{
		{
			name:       "wildcard namespace fails",
			token:      TestDefaultInitialManagementToken,
			ns:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "wildcard partition fails",
			token:      TestDefaultInitialManagementToken,
			ap:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "default agent in default namespace with initial management token",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusNotFound,
			expectErr:  `Unknown service ID "default/default/web"`,
		},
		{
			name:       "default agent in foo namespace with initial management token",
			token:      TestDefaultInitialManagementToken,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent in foo namespace with foo-web token",
			token:      webWriteFoo.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent in foo namespace with bar-web token",
			token:      webWriteBar.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "default agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "ap1 agent with initial management token in defaulted ns and ap",
			token:      TestDefaultInitialManagementToken,
			ap:         "default",
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "default" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:         "ap1 agent with initial management token in ap1",
			token:        TestDefaultInitialManagementToken,
			ap:           "ap1",
			applyAgentAp: true,
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
		},
		{
			name:       "ap1 agent with ap1-web:read token in ap1 ",
			token:      webWriteAp1.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent with ap2-web:read token in ap1",
			token:      webWriteAp2.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap1-web:read token in ap1 foo",
			token:      webWriteAp1.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap1-foo-web:read token in ap1 foo",
			token:      webWriteAp1Foo.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent with initial management token in ap1 foo",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_Checks(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	webReadFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	webReadAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service "web" { policy = "read" } } }`)
	require.NoError(t, err)
	webReadAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service "web" { policy = "read" } }`)
	require.NoError(t, err)

	// Insert some services and checks
	{
		fooMeta := acl.EnterpriseMeta{Partition: "default", Namespace: "foo"}
		fooSvc1 := structs.NodeService{
			ID:             "web",
			Service:        "web",
			EnterpriseMeta: fooMeta,
		}
		fooSvc2 := structs.NodeService{
			ID:             "api",
			Service:        "api",
			EnterpriseMeta: fooMeta,
		}
		fooChk1 := structs.HealthCheck{
			Node:           defaultAgent.config.NodeName,
			CheckID:        "web:health:1",
			Name:           "web:health",
			ServiceID:      "web",
			ServiceName:    "web",
			EnterpriseMeta: fooMeta,
		}
		fooChk2 := structs.HealthCheck{
			Node:           defaultAgent.config.NodeName,
			CheckID:        "api:health:1",
			Name:           "api:health",
			ServiceID:      "api",
			ServiceName:    "api",
			EnterpriseMeta: fooMeta,
		}
		require.NoError(t, defaultAgent.State.AddServiceWithChecks(&fooSvc1, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, defaultAgent.State.AddServiceWithChecks(&fooSvc2, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, defaultAgent.State.AddCheck(&fooChk1, TestDefaultInitialManagementToken, false))
		require.NoError(t, defaultAgent.State.AddCheck(&fooChk2, TestDefaultInitialManagementToken, false))

		ap1Meta := acl.EnterpriseMeta{Partition: "ap1", Namespace: "default"}
		ap1Svc1 := structs.NodeService{
			ID:             "web",
			Service:        "web",
			EnterpriseMeta: ap1Meta,
		}
		ap1Svc2 := structs.NodeService{
			ID:             "api",
			Service:        "api",
			EnterpriseMeta: ap1Meta,
		}
		ap1Chk1 := structs.HealthCheck{
			Node:           ap1Agent.config.NodeName,
			CheckID:        "web:health:1",
			Name:           "web:health",
			ServiceID:      "web",
			ServiceName:    "web",
			EnterpriseMeta: ap1Meta,
		}
		ap1Chk2 := structs.HealthCheck{
			Node:           ap1Agent.config.NodeName,
			CheckID:        "api:health:1",
			Name:           "api:health",
			ServiceID:      "api",
			ServiceName:    "api",
			EnterpriseMeta: ap1Meta,
		}
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&ap1Svc1, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&ap1Svc2, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddCheck(&ap1Chk1, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddCheck(&ap1Chk2, TestDefaultInitialManagementToken, false))

		ap1FooMeta := acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"}
		ap1FooSvc1 := structs.NodeService{
			ID:             "web",
			Service:        "web",
			EnterpriseMeta: ap1FooMeta,
		}
		ap1FooSvc2 := structs.NodeService{
			ID:             "api",
			Service:        "api",
			EnterpriseMeta: ap1FooMeta,
		}
		ap1FooChk1 := structs.HealthCheck{
			Node:           ap1Agent.config.NodeName,
			CheckID:        "web:health:1",
			Name:           "web:health",
			ServiceID:      "web",
			ServiceName:    "web",
			EnterpriseMeta: ap1FooMeta,
		}
		ap1FooChk2 := structs.HealthCheck{
			Node:           ap1Agent.config.NodeName,
			CheckID:        "api:health:1",
			Name:           "api:health",
			ServiceID:      "api",
			ServiceName:    "api",
			EnterpriseMeta: ap1FooMeta,
		}
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&ap1FooSvc1, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddServiceWithChecks(&ap1FooSvc2, nil, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddCheck(&ap1FooChk1, TestDefaultInitialManagementToken, false))
		require.NoError(t, ap1Agent.State.AddCheck(&ap1FooChk2, TestDefaultInitialManagementToken, false))
	}

	// END SETUP

	type testcase struct {
		name          string
		token, ap, ns string
		agent         *TestAgent
		applyAgentAp  bool
		expectCode    int
		expect        []types.CheckID
		expectErr     string
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req, err := http.NewRequest("GET", "/v1/agent/checks", nil)
		require.NoError(t, err)
		req.Header.Add("X-Consul-Token", tc.token)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" && !tc.applyAgentAp {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)
		require.Equalf(t, tc.expectCode, resp.Code, "err: %s", resp.Body.String())
		if tc.expectCode != http.StatusOK {
			if tc.expectErr != "" {
				require.Contains(t, resp.Body.String(), tc.expectErr)
			}
			return // skip comparison below
		}

		decoder := json.NewDecoder(resp.Body)
		var checks map[types.CheckID]*structs.HealthCheck
		err = decoder.Decode(&checks)
		require.NoError(t, err)

		require.Len(t, checks, len(tc.expect))
		for _, checkId := range tc.expect {
			// Ensure tc.expect exists
			chk, exists := checks[checkId]
			require.Truef(t, exists, "expected %q to exist", checkId)

			// Check that partition and namespace are equal to the request (or defaulted if blank)
			if tc.ap == "" {
				tc.ap = acl.DefaultPartitionName
			}
			if tc.ns == "" {
				tc.ns = acl.DefaultNamespaceName
			}
			require.Equalf(t, tc.ap, chk.Partition, "%q has wrong partition", checkId)
			require.Equalf(t, tc.ns, chk.Namespace, "%q has wrong namespace", checkId)
		}
	}
	tcs := []testcase{
		{
			name:       "wildcard namespace fails",
			token:      TestDefaultInitialManagementToken,
			ns:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "wildcard partition fails",
			token:      TestDefaultInitialManagementToken,
			ap:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "default agent in default namespace with initial management token",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{},
		},
		{
			name:       "default agent in foo namespace with initial management token",
			token:      TestDefaultInitialManagementToken,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{"web:health:1", "api:health:1"},
		},
		{
			name:       "default agent in foo namespace with foo-web token",
			token:      webReadFoo.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{"web:health:1"},
		},
		{
			name:       "default agent in foo namespace with bar-web token",
			token:      webReadBar.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{},
		},
		{
			name:       "default agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "ap1 agent with initial management token in defaulted ns and ap",
			token:      TestDefaultInitialManagementToken,
			ap:         "default",
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "default" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{"web:health:1", "api:health:1"},
		},
		{
			name:         "ap1 agent with initial management token in ap1 and defaulting partition to agent's partition",
			token:        TestDefaultInitialManagementToken,
			ap:           "ap1",
			applyAgentAp: true,
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
			expect:       []types.CheckID{"web:health:1", "api:health:1"},
		},
		{
			name:       "ap1 agent with ap1-web:read token in ap1 ",
			token:      webReadAp1.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{"web:health:1"},
		},
		{
			name:       "ap1 agent with ap2-web:read token in ap1",
			token:      webReadAp2.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{},
		},
		{
			name:       "ap1 agent with ap1-web:read token in ap1 foo",
			token:      webReadAp1.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{},
		},
		{
			name:       "ap1 agent with ap1-foo-web:read token in ap1 foo",
			token:      webReadAp1Foo.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{"web:health:1"},
		},
		{
			name:       "ap1 agent with initial management token in ap1 foo",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
			expect:     []types.CheckID{"web:health:1", "api:health:1"},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_RegisterCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	svcWriteFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service "web" { policy = "write" } service "api" { policy = "write" } } }`)
	require.NoError(t, err)
	svcWriteAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)

	svcFoo := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	svcAp1 := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
	}
	svcAp1Foo := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"},
	}

	// initialize some services for registering checks with
	require.NoError(t, defaultAgent.State.AddServiceWithChecks(&svcFoo, nil, TestDefaultInitialManagementToken, false))
	require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1, nil, svcWriteAp1.SecretID, false))
	require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1Foo, nil, svcWriteAp1Foo.SecretID, false))

	apiHealthCheckReg := api.AgentCheckRegistration{
		ID:                "api:health",
		Name:              "api:health",
		ServiceID:         "api",
		AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
	}

	// END SETUP

	type testcase struct {
		name         string
		body         api.AgentCheckRegistration
		ns, ap       string
		token        string
		applyAgentAp bool
		agent        *TestAgent
		expectCode   int
		expectErr    string
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req, err := http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(tc.body))
		require.NoError(t, err)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" && !tc.applyAgentAp {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		req.Header.Add("X-Consul-Token", tc.token)

		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)

		require.Equalf(t, tc.expectCode, resp.Code, "err: %v", resp.Body.String())
		if tc.expectErr != "" {
			require.Contains(t, resp.Body.String(), tc.expectErr)
			return
		}

		// Currently, our API doesn't return anything
		require.Empty(t, resp.Body.String())

		// request-level meta has higher precedence over body meta
		entMeta := &acl.EnterpriseMeta{Namespace: tc.ns, Partition: tc.ap}
		entMeta.Merge(&acl.EnterpriseMeta{Namespace: tc.body.Namespace, Partition: tc.body.Partition})

		// NewCheckID normalizes entMeta
		checkId := structs.NewCheckID(types.CheckID(tc.body.ID), entMeta)

		// Sanity check to ensure it made it into the local state
		require.NotNil(t, tc.agent.State.Check(checkId))

		t.Cleanup(func() {
			// avoid side effects for other tests by removing the check
			require.NoError(t, tc.agent.State.RemoveCheck(checkId))
		})
	}
	tcs := []testcase{
		{
			name:       "wildcard ns fails",
			body:       apiHealthCheckReg,
			ns:         pbnamespace.WildcardName,
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "bar ns fails",
			body:       apiHealthCheckReg,
			ns:         "bar",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusNotFound,
			expectErr:  `ServiceID "default/bar/api" does not exist`,
		},
		{
			name:       "write to foo with bar ACL token fails",
			body:       apiHealthCheckReg,
			ns:         "foo",
			token:      svcWriteBar.SecretID,
			agent:      defaultAgent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "write to foo with foo ACL token succeeds",
			body:       apiHealthCheckReg,
			ns:         "foo",
			token:      svcWriteFoo.SecretID,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name: "node-level check in non-default ns fails",
			body: api.AgentCheckRegistration{
				ID:                "node:health",
				Name:              "node:health",
				AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
			},
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusInternalServerError,
			expectErr:  "Node level check cannot be defined in a non-default namespace",
		},
		{
			name: "node-level check in default ns succeeds",
			body: api.AgentCheckRegistration{
				ID:                "node:health",
				Name:              "node:health",
				AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
			},
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name: "node-level check in partition ap1 succeeds",
			body: api.AgentCheckRegistration{
				ID:                "node:health",
				Name:              "node:health",
				AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
			},
			ap:         "ap1",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name: "node-level check in ap1 foo fails",
			body: api.AgentCheckRegistration{
				ID:                "node:health",
				Name:              "node:health",
				AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
			},
			ap:         "ap1",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusInternalServerError,
			expectErr:  "Node level check cannot be defined in a non-default namespace",
		},
		{
			name:       "wildcard partition fails",
			body:       apiHealthCheckReg,
			ap:         "*",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "ap1 agent write to ap1 with ap1 token",
			body:       apiHealthCheckReg,
			ap:         "ap1",
			token:      svcWriteAp1.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent write to ap with initial management token",
			body:       apiHealthCheckReg,
			ap:         "ap1",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:         "ap1 agent write to ap with initial management token and defaulting partition to agent's partition",
			body:         apiHealthCheckReg,
			ap:           "ap1",
			applyAgentAp: true,
			token:        TestDefaultInitialManagementToken,
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
		},
		{
			name:       "ap1 agent write to default",
			body:       apiHealthCheckReg,
			ap:         "default",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "default" which does not match agent partition "ap1"`,
		},
		{
			name:       "default agent write to ap1 fails",
			body:       apiHealthCheckReg,
			ap:         "ap1",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "ap1 agent write to ap1 with ap2 token fails",
			body:       apiHealthCheckReg,
			ap:         "ap1",
			token:      svcWriteAp2.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent write to ap2 with ap2 token fails",
			body:       apiHealthCheckReg,
			ap:         "ap2",
			token:      svcWriteAp2.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap2" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent write to ap1-foo with ap1 token fails",
			body:       apiHealthCheckReg,
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 write to ap1-foo with ap1-foo token",
			body:       apiHealthCheckReg,
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1Foo.SecretID,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 write to ap1-foo with initial management token",
			body:       apiHealthCheckReg,
			ap:         "ap1",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_DeregisterCheck(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// START SETUP

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	svcWriteFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service "web" { policy = "write" } service "api" { policy = "write" } } }`)
	require.NoError(t, err)
	svcWriteAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)

	svcFoo := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	svcAp1 := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
	}
	svcAp1Foo := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"},
	}

	// initialize some services for registering checks with
	require.NoError(t, defaultAgent.State.AddServiceWithChecks(&svcFoo, nil, TestDefaultInitialManagementToken, false))
	require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1, nil, svcWriteAp1.SecretID, false))
	require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1Foo, nil, svcWriteAp1Foo.SecretID, false))

	populateChecks := func() {
		require.NoError(t, defaultAgent.State.AddCheck(&structs.HealthCheck{
			CheckID:     "api:health",
			Name:        "api:health",
			ServiceID:   "api",
			ServiceName: "api",
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: "foo",
			},
		}, TestDefaultInitialManagementToken, false))

		require.NoError(t, defaultAgent.State.AddCheck(&structs.HealthCheck{
			CheckID: "node:health",
			Name:    "node:health",
		}, TestDefaultInitialManagementToken, false))

		require.NoError(t, ap1Agent.State.AddCheck(&structs.HealthCheck{
			CheckID:     "api:health",
			Name:        "api:health",
			ServiceID:   "api",
			ServiceName: "api",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "ap1",
			},
		}, TestDefaultInitialManagementToken, false))

		require.NoError(t, ap1Agent.State.AddCheck(&structs.HealthCheck{
			CheckID:     "api:health",
			Name:        "api:health",
			ServiceID:   "api",
			ServiceName: "api",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "ap1",
				Namespace: "foo",
			},
		}, TestDefaultInitialManagementToken, false))

		require.NoError(t, ap1Agent.State.AddCheck(&structs.HealthCheck{
			CheckID: "node:health",
			Name:    "node:health",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: "ap1",
			},
		}, TestDefaultInitialManagementToken, false))
	}
	populateChecks()

	// END SETUP

	type testcase struct {
		name         string
		ns, ap       string
		token        string
		applyAgentAp bool
		id           string
		agent        *TestAgent
		expectCode   int
		expectErr    string
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()

		req, err := http.NewRequest("PUT", "/v1/agent/check/deregister/"+tc.id, nil)
		require.NoError(t, err)
		if tc.ns != "" {
			req.Header.Add("X-Consul-Namespace", tc.ns)
		}
		if tc.ap != "" && !tc.applyAgentAp {
			req.Header.Add("X-Consul-Partition", tc.ap)
		}
		req.Header.Add("X-Consul-Token", tc.token)

		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)

		require.Equalf(t, tc.expectCode, resp.Code, "err: %v", resp.Body.String())
		if tc.expectErr != "" {
			require.Contains(t, resp.Body.String(), tc.expectErr)
			return
		}

		// Currently, our API doesn't return anything
		require.Empty(t, resp.Body.String())

		// request-level meta has higher precedence over body meta
		entMeta := &acl.EnterpriseMeta{Namespace: tc.ns, Partition: tc.ap}

		// NewCheckID normalizes entMeta here
		checkId := structs.NewCheckID(types.CheckID(tc.id), entMeta)
		require.Nil(t, defaultAgent.State.Check(checkId))

		t.Cleanup(populateChecks)
	}
	tcs := []testcase{
		{
			name:       "wildcard ns fails",
			ns:         pbnamespace.WildcardName,
			token:      TestDefaultInitialManagementToken,
			id:         "api:health",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "wildcard partition fails",
			ap:         pbnamespace.WildcardName,
			token:      TestDefaultInitialManagementToken,
			id:         "api:health",
			agent:      defaultAgent,
			expectCode: 400,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "default agent write to foo with bar token fails",
			ns:         "foo",
			token:      svcWriteBar.SecretID,
			id:         "api:health",
			agent:      defaultAgent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "default agent write to foo with foo token succeeds",
			ns:         "foo",
			token:      svcWriteFoo.SecretID,
			id:         "api:health",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent write to ap1 with ap1 token succeeds",
			ap:         "ap1",
			token:      svcWriteAp1.SecretID,
			id:         "api:health",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  `request targets partition "ap1" which does not match agent partition "default"`,
		},
		{
			name:       "default agent with initial management token can deregister node check",
			token:      TestDefaultInitialManagementToken,
			id:         "node:health",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with initial management token targeting node check in foo ns fails",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			id:         "node:health",
			agent:      defaultAgent,
			expectCode: http.StatusNotFound,
			expectErr:  `Unknown check ID "default/foo/node:health"`, // TODO: Provide more accurate error
		},
		{
			name:       "ap1 agent with initial management token can deregister ap1 node check",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			id:         "node:health",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:         "ap1 agent with initial management token can deregister ap1 node check and defautling to agent partition",
			token:        TestDefaultInitialManagementToken,
			ap:           "ap1",
			applyAgentAp: true,
			id:           "node:health",
			agent:        ap1Agent,
			expectCode:   http.StatusOK,
		},
		{
			name:       "ap1 agent with ap2 token write to ap1 fails",
			ap:         "ap1",
			token:      svcWriteAp2.SecretID,
			id:         "api:health",
			agent:      ap1Agent,
			expectCode: 403,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap1 token write to ap1",
			ap:         "ap1",
			token:      svcWriteAp1.SecretID,
			id:         "api:health",
			agent:      ap1Agent,
			expectCode: 200,
		},
		{
			name:       "ap1 agent with ap2 token write to ap2 fails",
			ap:         "ap2",
			token:      svcWriteAp2.SecretID,
			id:         "api:health",
			agent:      ap1Agent,
			expectCode: 400,
			expectErr:  `request targets partition "ap2" which does not match agent partition "ap1"`,
		},
		{
			name:       "ap1 agent with ap1 token write to ap1 foo fails",
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1.SecretID,
			id:         "api:health",
			agent:      ap1Agent,
			expectCode: 403,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap1-foo token write to ap1 foo",
			ap:         "ap1",
			ns:         "foo",
			token:      svcWriteAp1Foo.SecretID,
			id:         "api:health",
			agent:      ap1Agent,
			expectCode: 200,
		},
		{
			name:       "ap1 agent with initial management token write to ap1 foo",
			ap:         "ap1",
			ns:         "foo",
			token:      TestDefaultInitialManagementToken,
			id:         "api:health",
			agent:      ap1Agent,
			expectCode: 200,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_CheckUpdates(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// SETUP START

	defaultAgent, ap1Agent := makeDefaultAndAP1Agent(t)

	webWriteFoo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteBar, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "bar" { service "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteAp1, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { service "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteAp1Foo, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap1" { namespace "foo" { service "web" { policy = "write" } } }`)
	require.NoError(t, err)
	webWriteAp2, err := upsertTestTokenWithPolicyRules(defaultAgent.RPC, TestDefaultInitialManagementToken, "dc1", `partition "ap2" { service "web" { policy = "write" } }`)
	require.NoError(t, err)

	svcFoo := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	svcAp1 := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1"},
	}
	svcAp1Foo := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "ap1", Namespace: "foo"},
	}

	// initialize some services for registering checks with
	require.NoError(t, defaultAgent.State.AddServiceWithChecks(&svcFoo, nil, webWriteFoo.SecretID, false))
	require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1, nil, webWriteAp1.SecretID, false))
	require.NoError(t, ap1Agent.State.AddServiceWithChecks(&svcAp1Foo, nil, webWriteAp1Foo.SecretID, false))

	// initialize the TTL check - we cannot just add it to the state like we do for the service
	// because we need it to also setup the TTL check tracking etc. We could mimic all those things
	// but in this case its just easier to make the HTTP request and let it do its thing.
	{
		args := &api.AgentCheckRegistration{
			ID:                "web:health",
			Name:              "web:health",
			ServiceID:         "web",
			AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
		}

		req, err := http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp := httptest.NewRecorder()
		raw, err := defaultAgent.srv.AgentRegisterCheck(resp, req)
		require.Nil(t, raw)
		require.NoError(t, err)

		req, err = http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Partition", "ap1")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp = httptest.NewRecorder()
		raw, err = ap1Agent.srv.AgentRegisterCheck(resp, req)
		require.Nil(t, raw)
		require.NoError(t, err)

		req, err = http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Partition", "ap1")
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		resp = httptest.NewRecorder()
		raw, err = ap1Agent.srv.AgentRegisterCheck(resp, req)
		require.Nil(t, raw)
		require.NoError(t, err)
	}

	// SETUP END

	type testcase struct {
		name          string
		token, ap, ns string
		agent         *TestAgent
		expectCode    int
		expectErr     string
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()

		for _, sub := range []struct{ part, status string }{
			{"pass", "passing"},
			{"warn", "warning"},
			{"fail", "critical"},
			{"update", "passing"},
		} {
			t.Run(sub.part, func(t *testing.T) {
				t.Helper()
				url := fmt.Sprintf("/v1/agent/check/%s/web:health", sub.part)
				req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader([]byte(`{"Status": "`+sub.status+`"}`)))
				require.NoError(t, err)
				req.Header.Add("X-Consul-Token", tc.token)
				if tc.ap != "" {
					req.Header.Add("X-Consul-Partition", tc.ap)
				}
				if tc.ns != "" {
					req.Header.Add("X-Consul-Namespace", tc.ns)
				}

				resp := httptest.NewRecorder()
				tc.agent.srv.h.ServeHTTP(resp, req)
				require.Equalf(t, tc.expectCode, resp.Code, "resp: %v", resp.Body.String())
				if tc.expectCode != 200 {
					require.Contains(t, resp.Body.String(), tc.expectErr)
					return
				}

				chk := tc.agent.State.Check(structs.NewCheckID("web:health", &acl.EnterpriseMeta{
					Partition: tc.ap,
					Namespace: tc.ns,
				}))
				require.NotNil(t, chk)
				require.Equal(t, sub.status, chk.Status)
			})
		}
	}
	tcs := []testcase{
		{
			name:       "wildcard namespace fails",
			token:      TestDefaultInitialManagementToken,
			ns:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard namespace with this endpoint",
		},
		{
			name:       "wildcard partition fails",
			token:      TestDefaultInitialManagementToken,
			ap:         "*",
			agent:      defaultAgent,
			expectCode: http.StatusBadRequest,
			expectErr:  "Cannot use a wildcard partition with this endpoint",
		},
		{
			name:       "default agent with initial management token in defaulted partition and namespace",
			token:      TestDefaultInitialManagementToken,
			agent:      defaultAgent,
			expectCode: http.StatusNotFound,
			expectErr:  `Unknown check ID "default/default/web:health"`,
		},
		{
			name:       "default agent with bar token in foo namespace",
			token:      webWriteBar.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "default agent with bar token in bar namespace",
			token:      webWriteBar.SecretID,
			ns:         "bar",
			agent:      defaultAgent,
			expectCode: http.StatusNotFound,
			expectErr:  `Unknown check ID "default/bar/web:health"`,
		},
		{
			name:       "default agent with foo token in foo namespace",
			token:      webWriteFoo.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with initial management token in foo namespace",
			token:      webWriteFoo.SecretID,
			ns:         "foo",
			agent:      defaultAgent,
			expectCode: http.StatusOK,
		},
		{
			name:       "default agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      defaultAgent,
			expectCode: http.StatusNotFound,
			expectErr:  `Unknown check ID "ap1/default/web:health"`, // default agent did not register the check
		},
		{
			name:       "ap1 agent with ap1 token in ap1",
			token:      webWriteAp1.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent with initial management token in ap1",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent with ap1 token in ap1 foo",
			token:      webWriteAp1.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
		{
			name:       "ap1 agent with ap1-foo token in ap1 foo",
			token:      webWriteAp1Foo.SecretID,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent with initial management token in ap1 foo",
			token:      TestDefaultInitialManagementToken,
			ap:         "ap1",
			ns:         "foo",
			agent:      ap1Agent,
			expectCode: http.StatusOK,
		},
		{
			name:       "ap1 agent with ap2 token in ap1",
			token:      webWriteAp2.SecretID,
			ap:         "ap1",
			agent:      ap1Agent,
			expectCode: http.StatusForbidden,
			expectErr:  acl.ErrPermissionDenied.Error(),
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestAgent_Enterprise_ConnectAuthorize(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))
	target := "db"
	targetNS := "bar"

	for _, ns := range []string{"foo", targetNS} {
		_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", ns, nil)
		require.NoError(t, err)
	}

	// Create an intention
	var ixnId string
	{
		req := structs.IntentionRequest{
			Datacenter:   "dc1",
			Op:           structs.IntentionOpCreate,
			Intention:    structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		req.Intention.SourceNS = "foo"
		req.Intention.SourceName = "web"
		req.Intention.DestinationNS = targetNS
		req.Intention.DestinationName = target
		req.Intention.Action = structs.IntentionActionAllow

		require.NoError(t, a.RPC(context.Background(), "Intention.Apply", &req, &ixnId))
	}

	spiffeID := connect.TestSpiffeIDService(t, "web")
	spiffeID.Namespace = "foo"

	args := &structs.ConnectAuthorizeRequest{
		Target:         target,
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: targetNS},
		ClientCertURI:  spiffeID.URI().String(),
	}
	req, _ := http.NewRequest("POST", "/v1/agent/connect/authorize", jsonReader(args))
	resp := httptest.NewRecorder()
	// use this token as it has service:read on everything
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
	respRaw, err := a.srv.AgentConnectAuthorize(resp, req)
	require.NoError(t, err)

	obj := respRaw.(*connectAuthorizeResp)
	require.True(t, obj.Authorized)
	require.Contains(t, obj.Reason, "Matched")

	// Change the intention
	{
		req := structs.IntentionRequest{
			Datacenter:   "dc1",
			Op:           structs.IntentionOpUpdate,
			Intention:    structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		req.Intention.ID = ixnId
		req.Intention.SourceNS = "foo"
		req.Intention.SourceName = "web"
		req.Intention.DestinationNS = targetNS
		req.Intention.DestinationName = target
		req.Intention.Action = structs.IntentionActionDeny

		require.NoError(t, a.RPC(context.Background(), "Intention.Apply", &req, &ixnId))
	}

	// Short sleep lets the cache background refresh happen
	time.Sleep(100 * time.Millisecond)

	// Make the request again
	{
		req, _ := http.NewRequest("POST", "/v1/agent/connect/authorize", jsonReader(args))
		resp := httptest.NewRecorder()
		req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)
		respRaw, err := a.srv.AgentConnectAuthorize(resp, req)
		require.Nil(t, err)

		obj := respRaw.(*connectAuthorizeResp)
		require.False(t, obj.Authorized)
		require.Contains(t, obj.Reason, "Matched")
	}

	// create a token that should not be able to perform the authorization
	fooRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultInitialManagementToken, "dc1", `namespace "foo" { service_prefix "" { policy = "read" } }`)
	require.NoError(t, err)

	// Make the request again
	{
		req, _ := http.NewRequest("POST", "/v1/agent/connect/authorize", jsonReader(args))
		resp := httptest.NewRecorder()
		req.Header.Add("X-Consul-Token", fooRead.SecretID)
		respRaw, err := a.srv.AgentConnectAuthorize(resp, req)
		require.Error(t, err)
		require.True(t, acl.IsErrPermissionDenied(err))
		require.Nil(t, respRaw)
	}
}

func TestAgentConnectCALeafCert_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, "")
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	testrpc.WaitForActiveCARoot(t, a.RPC, "dc1", nil)

	// CA already setup by default by NewTestAgent but force a new one so we can
	// verify it was signed easily.
	ca1 := connect.TestCAConfigSet(t, a, nil)

	nsReq := pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name:        "foo",
			Description: "foo",
		},
	}
	var fooNS pbnamespace.Namespace
	require.NoError(t, a.RPC(context.Background(), "Namespace.Write", &nsReq, &fooNS))

	// Register a local service
	args := &structs.ServiceDefinition{
		ID:      "testLeaf",
		Name:    "test",
		Address: "127.0.0.1",
		Port:    8000,
		Check: structs.CheckType{
			TTL: 15 * time.Second,
		},
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}
	req, _ := http.NewRequest("PUT", "/v1/agent/service/register", jsonReader(args))
	resp := httptest.NewRecorder()
	_, err := a.srv.AgentRegisterService(resp, req)
	require.NoError(t, err)

	req, _ = http.NewRequest("GET", "/v1/agent/connect/ca/leaf/test", nil)
	req.Header.Add("X-Consul-Namespace", "foo")
	resp = httptest.NewRecorder()
	obj, err := a.srv.AgentConnectCALeafCert(resp, req)
	require.NoError(t, err)

	// Get the issued cert
	issued, ok := obj.(*structs.IssuedCert)
	require.True(t, ok)

	// Verify that the cert is signed by the CA
	requireLeafValidUnderCA(t, issued, ca1)

	require.Equal(t, "foo", issued.EnterpriseMeta.Namespace)

	uri, err := connect.ParseCertURIFromString(issued.ServiceURI)
	require.NoError(t, err)
	uriService, ok := uri.(*connect.SpiffeIDService)
	require.True(t, ok)
	require.Equal(t, "foo", uriService.Namespace)
}

func TestAgent_Enterprise_Partitioned_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	// SETUP START

	// defaultAgent is in server mode and is used to create relevant ACL entities.
	defaultAgent := NewTestAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForLeader(t, defaultAgent.RPC, "dc1")

	// insert partitions
	_, err := upsertTestPartition(defaultAgent.rpcClientPartitions, TestDefaultInitialManagementToken, "ap1", nil)
	require.NoError(t, err)
	_, err = upsertTestPartition(defaultAgent.rpcClientPartitions, TestDefaultInitialManagementToken, "ap2", nil)
	require.NoError(t, err)

	// need to wait until server spins up the partitioned serf instance
	retry.Run(t, func(r *retry.R) {
		parts, err := defaultAgent.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, parts, 3)
	})

	// ap1Agent is in client mode and should be limited to custom partition "part1".
	makeAp1Agent := func() *TestAgent {
		a := NewTestAgent(t, fmt.Sprintf(`
			server = false
			bootstrap = false
			partition = "ap1"
			acl {
				enabled = true
				default_policy = "deny"
				tokens {
					agent_recovery = "%s"
				}
			}
 		`, TestDefaultAgentRecoveryToken))
		part1AgentLAN := fmt.Sprintf("127.0.0.1:%d", a.Config.SerfPortLAN)
		_, err := defaultAgent.JoinLAN([]string{part1AgentLAN}, &acl.EnterpriseMeta{Partition: "ap1"})
		require.NoError(t, err)
		testrpc.WaitForLeader(t, a.RPC, "dc1")
		return a
	}
	ap1Agent := makeAp1Agent()

	// Create a mix of read/write policies for ap1/ap2
	type tokenKey struct {
		partition, resource, policy string
	}
	tokenBag := map[tokenKey]string{}
	for _, tk := range []tokenKey{
		{"ap1", "agent", "read"},
		{"ap1", "agent", "write"},
		{"ap2", "agent", "read"},
		{"ap2", "agent", "write"},
		{"ap1", "node", "read"},
		{"ap1", "node", "write"},
		{"ap2", "node", "read"},
		{"ap2", "node", "write"},
	} {
		tokenBag[tk] = makePolicyToken(t, defaultAgent, &structs.ACLPolicy{
			Name:  fmt.Sprintf("%s-%s", tk.resource, tk.policy),
			Rules: fmt.Sprintf(`%s_prefix "" { policy = "%s" }`, tk.resource, tk.policy),
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: tk.partition,
			},
		}).SecretID
	}

	// SETUP END

	type agentEndpoint struct {
		method, url, arg string
		body             interface{}
		// resource that authz is applied to
		resource string
		// optional func to clean up side-effects of endpoint
		cleanup func()
	}
	agentEndpoints := []agentEndpoint{
		{
			method:   "GET",
			url:      "/v1/agent/self",
			resource: "agent",
		},
		{
			method:   "GET",
			url:      "/v1/agent/metrics",
			resource: "agent",
		},
		{
			method:   "GET",
			url:      "/v1/agent/metrics/stream",
			resource: "agent",
		},
		{
			method:   "PUT",
			url:      "/v1/agent/reload",
			resource: "agent",
		},
		{
			method: "PUT",
			url:    "/v1/agent/join",
			// arbitrary valid address
			arg:      fmt.Sprintf("/127.0.0.1:%d", defaultAgent.Config.SerfPortLAN),
			resource: "agent",
		},
		{
			method: "PUT",
			url:    "/v1/agent/leave",
			cleanup: func() {
				// AgentLeave shuts down the agent so we re-create another one.
				if ap1Agent.shutdown {
					ap1Agent = makeAp1Agent()
				}
			},
			resource: "agent",
		},
		{
			method:   "GET",
			url:      "/v1/agent/monitor",
			resource: "agent",
		},
		{
			method:   "PUT",
			url:      "/v1/agent/token",
			arg:      "/acl_agent_token",
			body:     &api.AgentToken{Token: ""},
			resource: "agent",
		},
		{
			method:   "PUT",
			url:      "/v1/agent/maintenance",
			arg:      "?enable=true",
			resource: "node",
		},
	}

	type testcase struct {
		ep         agentEndpoint
		agent      *TestAgent
		token      string
		allowRead  bool
		allowWrite bool
	}
	run := func(t *testing.T, tc testcase) {
		t.Helper()
		if tc.ep.cleanup != nil {
			t.Cleanup(tc.ep.cleanup)
		}

		ctx, cancel := context.WithCancel(context.Background())
		cancel() // cancel early so streaming endpoints return.

		// Pass cancelable context here so we can return from streaming endpoints.
		req, _ := http.NewRequestWithContext(ctx, tc.ep.method, tc.ep.url+tc.ep.arg, jsonReader(tc.ep.body))
		req.Header.Add("X-Consul-Token", tc.token)

		resp := httptest.NewRecorder()
		tc.agent.srv.h.ServeHTTP(resp, req)
		if tc.allowWrite || (tc.ep.method == "GET" && tc.allowRead) {
			require.Equalf(t, http.StatusOK, resp.Code, "resp: %v", resp.Body.String())
		} else {
			require.Equalf(t, http.StatusForbidden, resp.Code, "resp: %v", resp.Body.String())
			require.Contains(t, resp.Body.String(), acl.ErrPermissionDenied.Error())
		}
	}

	t.Run("default agent cannot authz with ap1 token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      defaultAgent,
					ep:         ep,
					token:      tokenBag[tokenKey{"ap1", ep.resource, "write"}],
					allowRead:  false,
					allowWrite: false,
				})
			})
		}
	})

	t.Run("ap1 agent can read and write with ap1 write token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      tokenBag[tokenKey{"ap1", ep.resource, "write"}],
					allowRead:  true,
					allowWrite: true,
				})
			})
		}
	})

	t.Run("ap1 agent can read only with ap1 read token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      tokenBag[tokenKey{"ap1", ep.resource, "read"}],
					allowRead:  true,
					allowWrite: false,
				})
			})
		}
	})

	t.Run("ap1 agent cannnot authz with ap2 write token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      tokenBag[tokenKey{"ap2", ep.resource, "write"}],
					allowRead:  false,
					allowWrite: false,
				})
			})
		}
	})

	t.Run("ap1 agent cannnot authz with ap2 read token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      tokenBag[tokenKey{"ap2", ep.resource, "read"}],
					allowRead:  false,
					allowWrite: false,
				})
			})
		}
	})

	t.Run("ap1 agent can authz with agent recovery token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				tc := testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      TestDefaultAgentRecoveryToken,
					allowRead:  true,
					allowWrite: true,
				}
				if ep.resource == "node" {
					tc.allowWrite = false
				}
				run(t, tc)
			})
		}
	})

	t.Run("ap1 agent can read and write with initial management token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      TestDefaultInitialManagementToken,
					allowRead:  true,
					allowWrite: true,
				})
			})
		}
	})

	t.Run("ap1 agent cannot authz with another resource token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			var token string
			switch ep.resource {
			case "node":
				token = tokenBag[tokenKey{"ap1", "agent", "write"}]
			case "agent":
				token = tokenBag[tokenKey{"ap1", "node", "write"}]
			default:
				t.Error("unknown resource")
			}
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      token,
					allowRead:  false,
					allowWrite: false,
				})
			})
		}
	})
}

func makePolicyToken(t *testing.T, a *TestAgent, policy *structs.ACLPolicy) *structs.ACLToken {
	req, _ := http.NewRequest("PUT", "/v1/acl/policy", jsonReader(policy))
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)

	resp := httptest.NewRecorder()
	_, err := a.srv.ACLPolicyCreate(resp, req)
	require.NoError(t, err)

	token := &structs.ACLToken{
		Description:    policy.Name + "-token-for-test",
		Policies:       []structs.ACLTokenPolicyLink{{Name: policy.Name}},
		EnterpriseMeta: policy.EnterpriseMeta,
	}
	req, _ = http.NewRequest("PUT", "/v1/acl/token", jsonReader(token))
	req.Header.Add("X-Consul-Token", TestDefaultInitialManagementToken)

	resp = httptest.NewRecorder()
	raw, err := a.srv.ACLTokenCreate(resp, req)
	require.NoError(t, err)

	token, ok := raw.(*structs.ACLToken)
	require.True(t, ok)

	return token
}

// makeDefaultAndAP1Agent is used for agent endpoint tests
func makeDefaultAndAP1Agent(t *testing.T) (defaultAgent *TestAgent, ap1Agent *TestAgent) {
	t.Helper()
	defaultAgent = NewTestAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, defaultAgent.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	_, err := upsertTestPartition(defaultAgent.rpcClientPartitions, TestDefaultInitialManagementToken, "ap1", nil)
	require.NoError(t, err)

	// need to wait until server spins up the partitioned serf instance
	retry.Run(t, func(r *retry.R) {
		parts, err := defaultAgent.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, parts, 2)
	})

	ap1Agent = NewTestAgent(t, fmt.Sprintf(`
			server = false
			bootstrap = false
			partition = "ap1"
			acl {
				enabled = true
				default_policy = "deny"
				tokens {
					agent_recovery = "%s"
				}
			}
 		`, TestDefaultAgentRecoveryToken))
	part1AgentLAN := fmt.Sprintf("127.0.0.1:%d", ap1Agent.Config.SerfPortLAN)
	_, err = defaultAgent.JoinLAN([]string{part1AgentLAN}, &acl.EnterpriseMeta{Partition: "ap1"})
	require.NoError(t, err)
	testrpc.WaitForLeader(t, ap1Agent.RPC, "dc1")
	return defaultAgent, ap1Agent
}

func TestAgent_Self_VersionHasEnt(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	cases := map[string]struct {
		hcl       string
		expectXDS bool
	}{
		"normal": {
			hcl: "primary_datacenter = \"dc1\"",
		},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			a := NewTestAgent(t, tc.hcl)
			defer a.Shutdown()

			testrpc.WaitForTestAgent(t, a.RPC, "dc1")
			req, _ := http.NewRequest("GET", "/v1/agent/self", nil)
			resp := httptest.NewRecorder()
			a.srv.h.ServeHTTP(resp, req)

			dec := json.NewDecoder(resp.Body)
			var out map[string]map[string]interface{}
			require.NoError(t, dec.Decode(&out))
			require.Contains(t, out["Config"]["Version"], "ent")
		})
	}
}

func TestAgent_ForceLeave_MultipleSegment(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	ports := freeport.GetN(t, 2)
	hclConfig := `
		bind_addr = "127.0.0.1"
		advertise_addr = "127.0.0.1"
		datacenter = "dc1"
		bootstrap = true
		server = true
		performance {
			raft_multiplier = 1
		}
		segments = [{ name = "alpha"
					  port = ` + fmt.Sprintf("%d", ports[0]) + ` },
                    { name = "beta"
					  port = ` + fmt.Sprintf("%d", ports[1]) + ` }
                   ] `

	a1 := NewTestAgent(t, hclConfig)
	defer a1.Shutdown()
	testrpc.WaitForLeader(t, a1.RPC, "dc1")

	a2 := NewTestAgent(t, `
		node_name = "a2"
		server = false
		bootstrap = false
		segment = "alpha"
		leave_on_terminate = false
	`)

	a3 := NewTestAgent(t, `
		server = false
		bootstrap = false
		segment = "beta"
	`)
	defer a3.Shutdown()

	// Join a2 to alpha
	addr := fmt.Sprintf("127.0.0.1:%d", ports[0])
	_, err := a2.JoinLAN([]string{addr}, nil)
	require.NoError(t, err)

	// Join a3 to beta
	addr = fmt.Sprintf("127.0.0.1:%d", ports[1])
	_, err = a3.JoinLAN([]string{addr}, nil)
	require.NoError(t, err)

	// 2 nodes in each segment
	retry.Run(t, func(r *retry.R) {
		m, _ := a2.LANMembers(consul.LANMemberFilter{Segment: "alpha"})
		require.Equal(r, 2, len(m))
		m, _ = a3.LANMembers(consul.LANMemberFilter{Segment: "beta"})
		require.Equal(r, 2, len(m))
	})

	err = a2.Shutdown()
	require.NoError(t, err)
	retry.Run(t, func(r *retry.R) {
		select {
		case <-a2.ShutdownCh():
		default:
			r.Fatalf("should be closed")
		}
	})

	// Force leave node from a different segment should fail at client agent
	req, _ := http.NewRequest("PUT", fmt.Sprintf("/v1/agent/force-leave/%s?prune", a2.Config.NodeName), nil)
	_, err = a3.srv.AgentForceLeave(nil, req)
	require.Error(t, err)
	require.Contains(t, err.Error(), "No node found with name")

	// Force leave must succeed at server agents
	obj, err := a1.srv.AgentForceLeave(nil, req)
	require.NoError(t, err)
	require.Nil(t, obj)

	retry.Run(t, func(r *retry.R) {
		m, err := a1.LANMembers(consul.LANMemberFilter{Segment: "alpha"})
		require.NoError(r, err)
		require.Equal(r, 1, len(m))
	})
}
