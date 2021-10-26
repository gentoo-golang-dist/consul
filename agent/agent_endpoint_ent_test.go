//go:build consulent
// +build consulent

package agent

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbnamespace"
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
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", "foo", nil)
	require.NoError(t, err)

	policy, err := upsertTestCustomizedPolicy(a.RPC, TestDefaultMasterToken, "dc1", func(policy *structs.ACLPolicy) {
		policy.Rules = `service_prefix "" { policy = "write" }`
		policy.Namespace = "foo"
	})
	require.NoError(t, err)

	tok, err := upsertTestToken(a.RPC, TestDefaultMasterToken, "dc1", func(tok *structs.ACLToken) {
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
		body, _ := ioutil.ReadAll(result.Body)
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
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	srv1 := &structs.NodeService{
		ID:      "mysql",
		Service: "mysql",
		Tags:    []string{"master"},
		Meta: map[string]string{
			"foo": "bar",
		},
		Port:           5000,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	require.NoError(t, a.State.AddService(srv1, ""))

	srv2 := &structs.NodeService{
		ID:      "redis",
		Service: "redis",
		Tags:    []string{"master"},
		Meta: map[string]string{
			"foo": "bar",
		},
		Port:           5000,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
	}
	require.NoError(t, a.State.AddService(srv2, ""))

	srv3 := &structs.NodeService{
		ID:      "mysql",
		Service: "mysql",
		Tags:    []string{"master"},
		Meta: map[string]string{
			"foo": "bar",
		},
		Port:           5000,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
	}
	require.NoError(t, a.State.AddService(srv3, ""))

	req, _ := http.NewRequest("GET", "/v1/agent/services", nil)
	obj, err := a.srv.AgentServices(nil, req)
	require.NoError(t, err)
	val, ok := obj.(map[string]*api.AgentService)
	require.True(t, ok, "value not a map[string]*api.AgentService but is %T", obj)
	require.Len(t, val, 0)

	// re-issue the request looking in the correct namespace
	req, _ = http.NewRequest("GET", "/v1/agent/services", nil)
	req.Header.Add("X-Consul-Namespace", "foo")
	obj, err = a.srv.AgentServices(nil, req)
	require.NoError(t, err)
	val, ok = obj.(map[string]*api.AgentService)
	require.True(t, ok, "value not a map[string]*api.AgentService but is %T", obj)
	require.Len(t, val, 1)
	require.Contains(t, val, "mysql")
	require.Equal(t, 5000, val["mysql"].Port)
	require.Equal(t, srv1.Meta, val["mysql"].Meta)
	require.Equal(t, "foo", val["mysql"].Namespace)

	// now look in the bar namespace
	req, _ = http.NewRequest("GET", "/v1/agent/services", nil)
	req.Header.Add("X-Consul-Namespace", "bar")
	obj, err = a.srv.AgentServices(nil, req)
	require.NoError(t, err)
	val, ok = obj.(map[string]*api.AgentService)
	require.True(t, ok, "value not a map[string]*api.AgentService but is %T", obj)
	require.Len(t, val, 2)
	require.Contains(t, val, "mysql")
	require.Equal(t, 5000, val["mysql"].Port)
	require.Equal(t, srv1.Meta, val["mysql"].Meta)
	require.Equal(t, "bar", val["mysql"].Namespace)
	require.Contains(t, val, "redis")
	require.Equal(t, 5000, val["redis"].Port)
	require.Equal(t, srv1.Meta, val["redis"].Meta)
	require.Equal(t, "bar", val["redis"].Namespace)

	req, _ = http.NewRequest("GET", "/v1/agent/services", nil)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	obj, err = a.srv.AgentServices(nil, req)
	require.Nil(t, obj)
	bad, ok := err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)
}

func TestAgent_Enterprise_Services_ACLFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()
	a := NewTestAgent(t, TestACLConfig())
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")
	srv1 := &structs.NodeService{
		ID:             "mysql",
		Service:        "mysql",
		Tags:           []string{"master"},
		Port:           5000,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}
	a.State.AddService(srv1, "")

	t.Run("no token", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/agent/services?ns=foo", nil)
		obj, err := a.srv.AgentServices(nil, req)
		require.NoError(t, err)
		val, ok := obj.(map[string]*api.AgentService)
		require.True(t, ok)
		require.Len(t, val, 0)
	})

	t.Run("root token", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/agent/services?ns=foo&token=root", nil)
		obj, err := a.srv.AgentServices(nil, req)
		require.NoError(t, err)
		val, ok := obj.(map[string]*api.AgentService)
		require.True(t, ok)
		require.Len(t, val, 1)
	})
}

func TestAgent_Enterprise_Service(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil)+`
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
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))
	testrpc.WaitForLeader(t, a.RPC, "dc1")

	webReadFoo, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "foo" { service "web" { policy = "read" } }`)
	require.NoError(t, err)
	svcReadBar, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "bar" { service "api" { policy = "read" }  service "web" { policy = "read" } }`)
	require.NoError(t, err)

	// get the web service from ns foo
	req, err := http.NewRequest("GET", "/v1/agent/service/web?ns=foo", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Token", webReadFoo.SecretID)
	resp := httptest.NewRecorder()
	raw, err := a.srv.AgentService(resp, req)
	require.NoError(t, err)
	svc, ok := raw.(*api.AgentService)
	require.True(t, ok, "could not coerce %[1]+v of type %[1]T to an api.AgentService", raw)
	require.Equal(t, "web", svc.Service)
	require.Equal(t, "foo", svc.Namespace)
	require.Equal(t, 8181, svc.Port)

	// attempt to get the api service from ns foo - 404 as its in ns bar
	req, err = http.NewRequest("GET", "/v1/agent/service/api?ns=foo", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentService(resp, req)
	require.NoError(t, err)
	require.Nil(t, raw)
	res := resp.Result()
	require.Equal(t, 404, res.StatusCode)

	// attempt to get the web service from ns bar with a token to read from ns foo
	req, err = http.NewRequest("GET", "/v1/agent/service/web?ns=bar", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Token", webReadFoo.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.AgentService(resp, req)
	require.True(t, acl.IsErrPermissionDenied(err), "%v", err)

	// retrieve the web service from ns bar with the right token
	req, err = http.NewRequest("GET", "/v1/agent/service/web?ns=bar", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Token", svcReadBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentService(resp, req)
	require.NoError(t, err)
	svc, ok = raw.(*api.AgentService)
	require.True(t, ok)
	require.Equal(t, "web", svc.Service)
	require.Equal(t, "bar", svc.Namespace)
	require.Equal(t, 8182, svc.Port)

	// get the api service from the bar ns with an adequate token
	req, err = http.NewRequest("GET", "/v1/agent/service/api?ns=bar", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Token", svcReadBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentService(resp, req)
	require.NoError(t, err)
	svc, ok = raw.(*api.AgentService)
	require.True(t, ok)
	require.Equal(t, "api", svc.Service)
	require.Equal(t, "bar", svc.Namespace)
	require.Equal(t, 8183, svc.Port)

	req, err = http.NewRequest("GET", "/v1/agent/service/web", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	req.Header.Add("X-Consul-Token", svcReadBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentService(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	bad, ok := err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)
}

func TestAgent_Enterprise_ServiceRegisterAndDeregister(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	webWriteFoo, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "foo" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteBar, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "bar" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	defer a.Shutdown()

	args := api.AgentServiceRegistration{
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

	// ensure wildcard meta cannot be used
	req, err := http.NewRequest("PUT", "/v1/agent/service/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp := httptest.NewRecorder()
	raw, err := a.srv.AgentRegisterService(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	bad, ok := err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)

	// now register the service
	req, err = http.NewRequest("PUT", "/v1/agent/service/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", webWriteFoo.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentRegisterService(resp, req)
	require.NoError(t, err)
	require.Nil(t, raw)

	verifyWebService := func(t *testing.T, nsName string, exists bool) {
		t.Helper()
		// now check that the service was registered
		entMeta := structs.EnterpriseMeta{Namespace: nsName}
		webID := structs.NewServiceID("web", &entMeta)
		ns := a.State.Service(webID)

		if exists {
			require.NotNil(t, ns)
			require.Equal(t, nsName, ns.Namespace)
			require.Equal(t, "web", ns.ID)
			require.Equal(t, "web", ns.Service)
		} else {
			require.Nil(t, ns)
		}

		// now check that the sidecar was registered
		sidecarID := structs.NewServiceID("web-sidecar-proxy", &entMeta)
		ns = a.State.Service(sidecarID)
		if exists {
			require.NotNil(t, ns)
			require.Equal(t, nsName, ns.Namespace)
			require.Equal(t, "web-sidecar-proxy", ns.ID)
			require.Equal(t, "web-sidecar-proxy", ns.Service)
		} else {
			require.Nil(t, ns)
		}

		// verify that the check was registered and in the correct namespace
		checkID := structs.NewCheckID("web:health", &entMeta)
		chk := a.State.Check(checkID)
		if exists {
			require.NotNil(t, chk)
			require.Equal(t, nsName, chk.Namespace)
			require.Equal(t, types.CheckID("web:health"), chk.CheckID)
			require.Equal(t, "web", chk.ServiceID)
		} else {
			require.Nil(t, chk)
		}
	}

	verifyWebService(t, "foo", true)

	// register the service again but in a different namespace
	req, err = http.NewRequest("PUT", "/v1/agent/service/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "bar")
	req.Header.Add("X-Consul-Token", webWriteBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentRegisterService(resp, req)
	require.NoError(t, err)
	require.Nil(t, raw)

	verifyWebService(t, "bar", true)
	// make sure the service in ns foo is still there
	verifyWebService(t, "foo", true)

	// attempt to register the service without permissions
	req, err = http.NewRequest("PUT", "/v1/agent/service/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "baz")
	req.Header.Add("X-Consul-Token", webWriteBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentRegisterService(resp, req)
	require.Error(t, err)
	require.Nil(t, raw)
	require.True(t, acl.IsErrPermissionDenied(err), "%v", err)

	// ensure wildcard meta cannot be used
	req, err = http.NewRequest("DELETE", "/v1/agent/service/deregister/web", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentDeregisterService(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	bad, ok = err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)

	// now deregister without permissions
	req, err = http.NewRequest("DELETE", "/v1/agent/service/deregister/web", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "bar")
	req.Header.Add("X-Consul-Token", webWriteFoo.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentDeregisterService(resp, req)
	require.Error(t, err)
	require.Nil(t, raw)
	require.True(t, acl.IsErrPermissionDenied(err), "%v", err)

	// now deregister with permissions
	req, err = http.NewRequest("DELETE", "/v1/agent/service/deregister/web", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "bar")
	req.Header.Add("X-Consul-Token", webWriteBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentDeregisterService(resp, req)
	require.NoError(t, err)
	require.Nil(t, raw)

	// the service in ns bar should be gone
	verifyWebService(t, "bar", false)

	// but the service in ns foo should still be there
	verifyWebService(t, "foo", true)
}

func TestAgent_Enterprise_ServiceMaintenance(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	webWriteFoo, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "foo" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteBar, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "bar" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	defer a.Shutdown()

	svcFoo := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}

	svcBar := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
	}

	// initialize some services
	require.NoError(t, a.State.AddService(&svcFoo, webWriteFoo.SecretID))
	require.NoError(t, a.State.AddService(&svcBar, webWriteBar.SecretID))

	verifyServiceState := func(t *testing.T, nsName string, maintEnabled bool) {
		t.Helper()

		// now check that the service was registered
		entMeta := structs.EnterpriseMeta{Namespace: nsName}
		webID := structs.NewServiceID("web", &entMeta)
		ns := a.State.Service(webID)

		require.NotNil(t, ns)
		require.Equal(t, nsName, ns.Namespace)
		require.Equal(t, "web", ns.ID)
		require.Equal(t, "web", ns.Service)

		// verify that the check was registered and in the correct namespace
		checkID := serviceMaintCheckID(webID)
		chk := a.State.Check(checkID)

		if maintEnabled {
			require.NotNil(t, chk)
			require.Equal(t, nsName, chk.Namespace)
			require.Equal(t, types.CheckID("_service_maintenance:web"), chk.CheckID)
			require.Equal(t, "web", chk.ServiceID)
		} else {
			require.Nil(t, chk)
		}
	}

	verifyServiceState(t, "foo", false)
	verifyServiceState(t, "bar", false)

	// ensure wildcard meta cannot be used
	req, err := http.NewRequest("PUT", "/v1/agent/service/maintenance/web?enable=true", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp := httptest.NewRecorder()
	raw, err := a.srv.AgentServiceMaintenance(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	bad, ok := err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)

	verifyServiceState(t, "foo", false)
	verifyServiceState(t, "bar", false)

	// acl failure
	req, err = http.NewRequest("PUT", "/v1/agent/service/maintenance/web?enable=true", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", webWriteBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentServiceMaintenance(resp, req)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "%v", err)
	require.Nil(t, raw)

	verifyServiceState(t, "foo", false)
	verifyServiceState(t, "bar", false)

	// now put the one in ns foo into maintenance
	req, err = http.NewRequest("PUT", "/v1/agent/service/maintenance/web?enable=true", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", webWriteFoo.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.AgentServiceMaintenance(resp, req)
	require.NoError(t, err)

	verifyServiceState(t, "foo", true)
	verifyServiceState(t, "bar", false)

	// now put the one in ns bar into maintenance
	req, err = http.NewRequest("PUT", "/v1/agent/service/maintenance/web?enable=true", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "bar")
	req.Header.Add("X-Consul-Token", webWriteBar.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.AgentServiceMaintenance(resp, req)
	require.NoError(t, err)

	verifyServiceState(t, "foo", true)
	verifyServiceState(t, "bar", true)

	// now bring the one in ns foo out of maintenance
	req, err = http.NewRequest("PUT", "/v1/agent/service/maintenance/web?enable=false", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", webWriteFoo.SecretID)
	resp = httptest.NewRecorder()
	_, err = a.srv.AgentServiceMaintenance(resp, req)
	require.NoError(t, err)

	verifyServiceState(t, "foo", false)
	// shouldn't have affected the one in bar
	verifyServiceState(t, "bar", true)
}

func TestAgent_Enterprise_Checks(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	webWriteFoo, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "foo" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	webWriteBar, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "bar" { service_prefix "web" { policy = "write" } }`)
	require.NoError(t, err)
	defer a.Shutdown()

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	svcFoo := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: fooMeta,
	}
	svcFoo2 := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: fooMeta,
	}
	fooChk1 := structs.HealthCheck{
		Node:           a.config.NodeName,
		CheckID:        "web:health:1",
		Name:           "web:health",
		ServiceID:      "web",
		ServiceName:    "web",
		EnterpriseMeta: fooMeta,
	}
	fooChk2 := structs.HealthCheck{
		Node:           a.config.NodeName,
		CheckID:        "web:health:2",
		Name:           "web:health",
		ServiceID:      "web",
		ServiceName:    "web",
		EnterpriseMeta: fooMeta,
	}
	fooChk3 := structs.HealthCheck{
		Node:           a.config.NodeName,
		CheckID:        "api:health",
		Name:           "api:health",
		ServiceID:      "api",
		ServiceName:    "api",
		EnterpriseMeta: fooMeta,
	}

	svcBar := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
	}
	barChk1 := structs.HealthCheck{
		Node:           a.config.NodeName,
		CheckID:        "web:health:1",
		Name:           "web:health",
		ServiceID:      "web",
		ServiceName:    "web",
		EnterpriseMeta: barMeta,
	}
	barChk2 := structs.HealthCheck{
		Node:           a.config.NodeName,
		CheckID:        "web:health:2",
		Name:           "web:health",
		ServiceID:      "web",
		ServiceName:    "web",
		EnterpriseMeta: barMeta,
	}

	// initialize some services
	require.NoError(t, a.State.AddService(&svcFoo, webWriteFoo.SecretID))
	require.NoError(t, a.State.AddService(&svcBar, webWriteBar.SecretID))
	require.NoError(t, a.State.AddService(&svcFoo2, TestDefaultMasterToken))

	// initialize some checks
	require.NoError(t, a.State.AddCheck(&fooChk1, webWriteFoo.SecretID))
	require.NoError(t, a.State.AddCheck(&fooChk2, webWriteFoo.SecretID))
	require.NoError(t, a.State.AddCheck(&fooChk3, TestDefaultMasterToken))
	require.NoError(t, a.State.AddCheck(&barChk1, webWriteBar.SecretID))
	require.NoError(t, a.State.AddCheck(&barChk2, webWriteBar.SecretID))

	// ensure wildcard meta cannot be used
	req, err := http.NewRequest("GET", "/v1/agent/checks", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp := httptest.NewRecorder()
	raw, err := a.srv.AgentChecks(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	bad, ok := err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)

	verifyCheckInMap := func(t *testing.T, m map[types.CheckID]*structs.HealthCheck, nsName string, checkID types.CheckID, exists bool) {
		check, ok := m[checkID]
		require.Equal(t, exists, ok)
		if exists {
			require.Equal(t, nsName, check.Namespace)
		}
	}

	// real request - no acl filter
	req, err = http.NewRequest("GET", "/v1/agent/checks", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentChecks(resp, req)
	require.NoError(t, err)
	require.NotNil(t, raw)
	checks, ok := raw.(map[types.CheckID]*structs.HealthCheck)
	require.True(t, ok)
	require.Len(t, checks, 3)
	verifyCheckInMap(t, checks, "foo", "api:health", true)
	verifyCheckInMap(t, checks, "foo", "web:health:1", true)
	verifyCheckInMap(t, checks, "foo", "web:health:2", true)

	req, err = http.NewRequest("GET", "/v1/agent/checks", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", webWriteFoo.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentChecks(resp, req)
	require.NoError(t, err)
	require.NotNil(t, raw)
	checks, ok = raw.(map[types.CheckID]*structs.HealthCheck)
	require.True(t, ok)
	require.Len(t, checks, 2)
	verifyCheckInMap(t, checks, "foo", "api:health", false)
	verifyCheckInMap(t, checks, "foo", "web:health:1", true)
	verifyCheckInMap(t, checks, "foo", "web:health:2", true)

	req, err = http.NewRequest("GET", "/v1/agent/checks", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "bar")
	req.Header.Add("X-Consul-Token", webWriteBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentChecks(resp, req)
	require.NoError(t, err)
	require.NotNil(t, raw)
	checks, ok = raw.(map[types.CheckID]*structs.HealthCheck)
	require.True(t, ok)
	require.Len(t, checks, 2)
	verifyCheckInMap(t, checks, "bar", "api:health", false)
	verifyCheckInMap(t, checks, "bar", "web:health:1", true)
	verifyCheckInMap(t, checks, "bar", "web:health:2", true)
}

func TestAgent_Enterprise_CheckRegisterDeregister(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	svcWriteFoo, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "foo" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteBar, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "bar" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	defer a.Shutdown()

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	svcFoo := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: fooMeta,
	}
	svcFoo2 := structs.NodeService{
		ID:             "api",
		Service:        "api",
		EnterpriseMeta: fooMeta,
	}

	svcBar := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: barMeta,
	}

	// initialize some services for registering checks with
	require.NoError(t, a.State.AddService(&svcFoo, svcWriteFoo.SecretID))
	require.NoError(t, a.State.AddService(&svcBar, svcWriteBar.SecretID))
	require.NoError(t, a.State.AddService(&svcFoo2, TestDefaultMasterToken))

	args := &api.AgentCheckRegistration{
		ID:                "api:health",
		Name:              "api:health",
		ServiceID:         "api",
		AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
	}

	// attempt to register check in the wildcard ns
	req, err := http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp := httptest.NewRecorder()
	raw, err := a.srv.AgentRegisterCheck(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	bad, ok := err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)

	// now register in a real ns with the service missing
	req, err = http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "bar")
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp = httptest.NewRecorder()
	_, err = a.srv.AgentRegisterCheck(resp, req)
	require.Error(t, err)
	require.Contains(t, err.Error(), "ServiceID \"default/bar/api\" does not exist")

	// now register but without the correct ACLs
	req, err = http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", svcWriteBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentRegisterCheck(resp, req)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err))
	require.Nil(t, raw)

	// now register in the correct ns
	req, err = http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", svcWriteFoo.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentRegisterCheck(resp, req)
	require.NoError(t, err)
	require.Nil(t, raw)

	// quick check to ensure it made it into the local state
	chk := a.State.Check(structs.NewCheckID("api:health", &structs.EnterpriseMeta{Namespace: "foo"}))
	require.NotNil(t, chk)
	require.Equal(t, "foo", chk.Namespace)

	// attempt to register a node level check in a non-default ns
	args = &api.AgentCheckRegistration{
		ID:                "node:health",
		Name:              "node:health",
		AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
	}

	req, err = http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentRegisterCheck(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Node level check cannot be defined in a non-default namespace")

	// attempt to deregister check with a wildcard ns
	req, err = http.NewRequest("DELETE", "/v1/agent/check/deregister/api:health", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentDeregisterCheck(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	bad, ok = err.(BadRequestError)
	require.True(t, ok)
	require.Equal(t, "Cannot use a wildcard namespace with this endpoint", bad.Reason)

	// attempt to deregister without perms in the right ns
	req, err = http.NewRequest("DELETE", "/v1/agent/check/deregister/api:health", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", svcWriteBar.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentDeregisterCheck(resp, req)
	require.Nil(t, raw)
	require.Error(t, err)
	require.True(t, acl.IsErrPermissionDenied(err), "%v", err)

	// now actually deregister
	req, err = http.NewRequest("DELETE", "/v1/agent/check/deregister/api:health", nil)
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", svcWriteFoo.SecretID)
	resp = httptest.NewRecorder()
	raw, err = a.srv.AgentDeregisterCheck(resp, req)
	require.Nil(t, raw)
	require.NoError(t, err)

	require.Nil(t, a.State.Check(structs.NewCheckID("api:health", &structs.EnterpriseMeta{Namespace: "foo"})))
}

func TestAgent_Enterprise_CheckUpdates(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()
	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	svcWriteFoo, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "foo" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	svcWriteBar, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "bar" { service "web" { policy = "write" } service "api" { policy = "write" } }`)
	require.NoError(t, err)
	defer a.Shutdown()

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	svcFoo := structs.NodeService{
		ID:             "web",
		Service:        "web",
		EnterpriseMeta: fooMeta,
	}

	// initialize some services for registering checks with
	require.NoError(t, a.State.AddService(&svcFoo, svcWriteFoo.SecretID))

	// initialize the TTL check - we cannot just add it to the state like we do for the service
	// because we need it to also setup the TTL check tracking etc. We could mimic all those things
	// but in this case its just easier to make the HTTP request and let it do its thing.
	args := &api.AgentCheckRegistration{
		ID:                "web:health",
		Name:              "web:health",
		ServiceID:         "web",
		AgentServiceCheck: api.AgentServiceCheck{TTL: "30s"},
	}
	req, err := http.NewRequest("PUT", "/v1/agent/check/register", jsonBody(args))
	require.NoError(t, err)
	req.Header.Add("X-Consul-Namespace", "foo")
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
	resp := httptest.NewRecorder()
	raw, err := a.srv.AgentRegisterCheck(resp, req)
	require.Nil(t, raw)
	require.NoError(t, err)

	wildcardNotAccepted := func(t *testing.T, method, part string, exec func(*HTTPHandlers, http.ResponseWriter, *http.Request) (interface{}, error)) {
		t.Helper()
		url := fmt.Sprintf("/v1/agent/check/%s/web:health", part)
		req, err := http.NewRequest(method, url, bytes.NewReader([]byte(`{"Status": "critical"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Namespace", pbnamespace.WildcardName)
		req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
		resp := httptest.NewRecorder()

		raw, err := exec(a.srv, resp, req)
		require.Nil(t, raw)
		require.Equal(t, BadRequestError{Reason: "Cannot use a wildcard namespace with this endpoint"}, err)
	}

	permissionDenied := func(t *testing.T, method, part string, exec func(*HTTPHandlers, http.ResponseWriter, *http.Request) (interface{}, error)) {
		t.Helper()
		url := fmt.Sprintf("/v1/agent/check/%s/web:health", part)
		req, err := http.NewRequest(method, url, bytes.NewReader([]byte(`{"Status": "critical"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", svcWriteBar.SecretID)
		resp := httptest.NewRecorder()

		raw, err := exec(a.srv, resp, req)
		require.Nil(t, raw)
		require.True(t, acl.IsErrPermissionDenied(err), "%v", err)
	}

	wrongNamespace := func(t *testing.T, method, part string, exec func(*HTTPHandlers, http.ResponseWriter, *http.Request) (interface{}, error)) {
		t.Helper()
		url := fmt.Sprintf("/v1/agent/check/%s/web:health", part)
		req, err := http.NewRequest(method, url, bytes.NewReader([]byte(`{"Status": "critical"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Namespace", "bar")
		req.Header.Add("X-Consul-Token", svcWriteBar.SecretID)
		resp := httptest.NewRecorder()

		raw, err := exec(a.srv, resp, req)
		require.Nil(t, raw)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Unknown check \"default/bar/web:health\"")
	}

	updateSuccess := func(t *testing.T, method, part, status string, exec func(*HTTPHandlers, http.ResponseWriter, *http.Request) (interface{}, error)) {
		t.Helper()
		url := fmt.Sprintf("/v1/agent/check/%s/web:health", part)
		req, err := http.NewRequest(method, url, bytes.NewReader([]byte(`{"Status": "`+status+`"}`)))
		require.NoError(t, err)
		req.Header.Add("X-Consul-Namespace", "foo")
		req.Header.Add("X-Consul-Token", svcWriteFoo.SecretID)
		resp := httptest.NewRecorder()

		raw, err := exec(a.srv, resp, req)
		require.Nil(t, raw)
		require.NoError(t, err)

		chk := a.State.Check(structs.NewCheckID("web:health", &fooMeta))
		require.NotNil(t, chk)
		require.Equal(t, status, chk.Status)
	}

	// no wildcard meta allowed
	wildcardNotAccepted(t, "GET", "pass", (*HTTPHandlers).AgentCheckPass)
	wildcardNotAccepted(t, "GET", "warn", (*HTTPHandlers).AgentCheckWarn)
	wildcardNotAccepted(t, "GET", "fail", (*HTTPHandlers).AgentCheckFail)
	wildcardNotAccepted(t, "PUT", "update", (*HTTPHandlers).AgentCheckUpdate)

	// namespaced acls enforced properly
	permissionDenied(t, "GET", "pass", (*HTTPHandlers).AgentCheckPass)
	permissionDenied(t, "GET", "warn", (*HTTPHandlers).AgentCheckWarn)
	permissionDenied(t, "GET", "fail", (*HTTPHandlers).AgentCheckFail)
	permissionDenied(t, "PUT", "update", (*HTTPHandlers).AgentCheckUpdate)

	// attempt to update the TTL check status for check in another namespace
	wrongNamespace(t, "GET", "pass", (*HTTPHandlers).AgentCheckPass)
	wrongNamespace(t, "GET", "warn", (*HTTPHandlers).AgentCheckWarn)
	wrongNamespace(t, "GET", "fail", (*HTTPHandlers).AgentCheckFail)
	wrongNamespace(t, "PUT", "update", (*HTTPHandlers).AgentCheckUpdate)

	// successful updates
	updateSuccess(t, "GET", "pass", "passing", (*HTTPHandlers).AgentCheckPass)
	updateSuccess(t, "GET", "warn", "warning", (*HTTPHandlers).AgentCheckWarn)
	updateSuccess(t, "GET", "fail", "critical", (*HTTPHandlers).AgentCheckFail)
	updateSuccess(t, "PUT", "update", "passing", (*HTTPHandlers).AgentCheckUpdate)
}

func TestAgent_Enterprise_ConnectAuthorize(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))
	target := "db"
	targetNS := "bar"

	for _, ns := range []string{"foo", targetNS} {
		_, err := upsertTestNamespace(a.RPC, TestDefaultMasterToken, "dc1", ns, nil)
		require.NoError(t, err)
	}

	// Create an intention
	var ixnId string
	{
		req := structs.IntentionRequest{
			Datacenter:   "dc1",
			Op:           structs.IntentionOpCreate,
			Intention:    structs.TestIntention(t),
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}
		req.Intention.SourceNS = "foo"
		req.Intention.SourceName = "web"
		req.Intention.DestinationNS = targetNS
		req.Intention.DestinationName = target
		req.Intention.Action = structs.IntentionActionAllow

		require.NoError(t, a.RPC("Intention.Apply", &req, &ixnId))
	}

	spiffeID := connect.TestSpiffeIDService(t, "web")
	spiffeID.Namespace = "foo"

	args := &structs.ConnectAuthorizeRequest{
		Target:         target,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: targetNS},
		ClientCertURI:  spiffeID.URI().String(),
	}
	req, _ := http.NewRequest("POST", "/v1/agent/connect/authorize", jsonReader(args))
	resp := httptest.NewRecorder()
	// use this token as it has service:read on everything
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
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
			WriteRequest: structs.WriteRequest{Token: TestDefaultMasterToken},
		}
		req.Intention.ID = ixnId
		req.Intention.SourceNS = "foo"
		req.Intention.SourceName = "web"
		req.Intention.DestinationNS = targetNS
		req.Intention.DestinationName = target
		req.Intention.Action = structs.IntentionActionDeny

		require.NoError(t, a.RPC("Intention.Apply", &req, &ixnId))
	}

	// Short sleep lets the cache background refresh happen
	time.Sleep(100 * time.Millisecond)

	// Make the request again
	{
		req, _ := http.NewRequest("POST", "/v1/agent/connect/authorize", jsonReader(args))
		resp := httptest.NewRecorder()
		req.Header.Add("X-Consul-Token", TestDefaultMasterToken)
		respRaw, err := a.srv.AgentConnectAuthorize(resp, req)
		require.Nil(t, err)

		obj := respRaw.(*connectAuthorizeResp)
		require.False(t, obj.Authorized)
		require.Contains(t, obj.Reason, "Matched")
	}

	// create a token that should not be able to perform the authorization
	fooRead, err := upsertTestTokenWithPolicyRules(a.RPC, TestDefaultMasterToken, "dc1", `namespace "foo" { service_prefix "" { policy = "read" } }`)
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
		Namespace: pbnamespace.Namespace{
			Name:        "foo",
			Description: "foo",
		},
	}
	var fooNS pbnamespace.Namespace
	require.NoError(t, a.RPC("Namespace.Write", &nsReq, &fooNS))

	// Register a local service
	args := &structs.ServiceDefinition{
		ID:      "testLeaf",
		Name:    "test",
		Address: "127.0.0.1",
		Port:    8000,
		Check: structs.CheckType{
			TTL: 15 * time.Second,
		},
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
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
	_, err := upsertTestPartition(defaultAgent.rpcClientPartitions, TestDefaultMasterToken, "ap1", nil)
	require.NoError(t, err)
	_, err = upsertTestPartition(defaultAgent.rpcClientPartitions, TestDefaultMasterToken, "ap2", nil)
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
					agent_master = "%s"
				}
			}
 		`, TestDefaultAgentMasterToken))
		part1AgentLAN := fmt.Sprintf("127.0.0.1:%d", a.Config.SerfPortLAN)
		_, err := defaultAgent.JoinLAN([]string{part1AgentLAN}, &structs.EnterpriseMeta{Partition: "ap1"})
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
			EnterpriseMeta: structs.EnterpriseMeta{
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
			require.Equal(t, acl.ErrPermissionDenied.Error(), resp.Body.String())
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

	t.Run("ap1 agent cannot authz with agent master token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      TestDefaultAgentMasterToken,
					allowRead:  false,
					allowWrite: false,
				})
			})
		}
	})

	t.Run("ap1 agent can read and write with master token", func(t *testing.T) {
		for _, ep := range agentEndpoints {
			t.Run(ep.method+ep.url, func(t *testing.T) {
				run(t, testcase{
					agent:      ap1Agent,
					ep:         ep,
					token:      TestDefaultMasterToken,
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
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)

	resp := httptest.NewRecorder()
	_, err := a.srv.ACLPolicyCreate(resp, req)
	require.NoError(t, err)

	token := &structs.ACLToken{
		Description:    policy.Name + "-token-for-test",
		Policies:       []structs.ACLTokenPolicyLink{{Name: policy.Name}},
		EnterpriseMeta: policy.EnterpriseMeta,
	}
	req, _ = http.NewRequest("PUT", "/v1/acl/token", jsonReader(token))
	req.Header.Add("X-Consul-Token", TestDefaultMasterToken)

	resp = httptest.NewRecorder()
	raw, err := a.srv.ACLTokenCreate(resp, req)
	require.NoError(t, err)

	token, ok := raw.(*structs.ACLToken)
	require.True(t, ok)

	return token
}
