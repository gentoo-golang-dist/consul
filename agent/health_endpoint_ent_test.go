//go:build consulent

package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

// This test is meant to handle all the various HTTP endpoints of the Health API. The test
// is structured this way to minimize the number of test agents that the test suite will have
// to spin up. These are all read only operations on test data after the data is setup. The
// various helper functions used throughout are shared with the Catalog HTTP enterprise
// tests and are defined with those other tests.
func TestHealth_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// TODO(partitions): add test cases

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

	t.Run("list-checks-for-service-no-wildcard", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/checks/web")
		addQueryParam(req, "ns", "*")

		_, err := a.srv.HealthServiceChecks(resp, req)

		requireWildcardNSError(t, err)
	})

	t.Run("list-checks-for-service", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/checks/web")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.HealthServiceChecks(resp, req)
		require.NoError(t, err)

		checks, ok := raw.(structs.HealthChecks)
		require.True(t, ok)

		require.Len(t, checks, 1)
		require.Equal(t, types.CheckID("web-chk"), checks[0].CheckID)
		require.Equal(t, "foo", checks[0].EnterpriseMeta.Namespace)
	})

	t.Run("list-nodes-for-service-no-wildcard", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/service/web")
		addQueryParam(req, "ns", "*")

		_, err := a.srv.HealthServiceNodes(resp, req)

		requireWildcardNSError(t, err)
	})

	t.Run("list-nodes-for-service", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/service/web")
		addQueryParam(req, "ns", "bar")

		raw, err := a.srv.HealthServiceNodes(resp, req)
		require.NoError(t, err)

		nodes, ok := raw.(structs.CheckServiceNodes)
		require.True(t, ok)

		require.Len(t, nodes, 1)
		require.NotNil(t, nodes[0].Node)
		require.Equal(t, "test-node", nodes[0].Node.Node)
		require.NotNil(t, nodes[0].Service)
		require.Equal(t, "web", nodes[0].Service.Service)
		require.Equal(t, "bar", nodes[0].Service.EnterpriseMeta.Namespace)
		require.Len(t, nodes[0].Checks, 1)
		require.Equal(t, types.CheckID("web-chk"), nodes[0].Checks[0].CheckID)
		require.Equal(t, "bar", nodes[0].Checks[0].EnterpriseMeta.Namespace)
	})

	t.Run("list-nodes-for-service-sameness-group", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/service/sameness-group-service")
		addQueryParam(req, "sg", "test-sameness-group")
		addQueryParam(req, "partition", "b")
		addQueryParam(req, "namespace", "foo")

		raw, err := a.srv.HealthServiceNodes(resp, req)
		require.NoError(t, err)

		nodes, ok := raw.(structs.CheckServiceNodes)
		require.True(t, ok)

		require.Len(t, nodes, 1)
		require.NotNil(t, nodes[0].Node)
		require.Equal(t, "test-node-three", nodes[0].Node.Node)
		require.NotNil(t, nodes[0].Service)
		require.Equal(t, "sameness-group-service", nodes[0].Service.Service)
		require.Equal(t, "b", nodes[0].Service.EnterpriseMeta.Partition)
		require.Equal(t, "foo", nodes[0].Service.EnterpriseMeta.Namespace)
		require.Len(t, nodes[0].Checks, 1)
		require.Equal(t, types.CheckID("sameness-group-service-chk"), nodes[0].Checks[0].CheckID)
		require.Equal(t, "foo", nodes[0].Checks[0].EnterpriseMeta.Namespace)
		require.Equal(t, "b", nodes[0].Checks[0].EnterpriseMeta.Partition)

		// set the check for partition b to critical so it will then fall back
		// to the service in partition a which is the next member of the service group.
		require.NoError(t, upsertTestCheck(a.RPC, "", "dc1", "sameness-group-service-chk", "test-node-three", "foo", "b", func(hc *structs.HealthCheck) {
			hc.ServiceName = "sameness-group-service"
			hc.ServiceID = "sameness-group-service"
			hc.Status = "critical"
		}))

		raw, err = a.srv.HealthServiceNodes(resp, req)
		require.NoError(t, err)

		nodes, ok = raw.(structs.CheckServiceNodes)
		require.True(t, ok)

		require.Len(t, nodes, 1)
		require.NotNil(t, nodes[0].Node)
		require.Equal(t, "test-node-two", nodes[0].Node.Node)
		require.NotNil(t, nodes[0].Service)
		require.Equal(t, "sameness-group-service", nodes[0].Service.Service)
		require.Equal(t, "foo", nodes[0].Service.EnterpriseMeta.Namespace)
		require.Equal(t, "a", nodes[0].Service.EnterpriseMeta.Partition)
		require.Len(t, nodes[0].Checks, 1)
		require.Equal(t, types.CheckID("sameness-group-service-chk"), nodes[0].Checks[0].CheckID)
		require.Equal(t, "foo", nodes[0].Checks[0].EnterpriseMeta.Namespace)
		require.Equal(t, "a", nodes[0].Checks[0].EnterpriseMeta.Partition)

		// streaming is not supported for sameness group queries
		require.Equal(t, "blocking-query", resp.Header().Get("X-Consul-Query-Backend"))
	})

	t.Run("list-nodes-for-connect-service-no-wildcard", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/connect/api")
		addQueryParam(req, "ns", "*")

		_, err := a.srv.HealthServiceNodes(resp, req)

		requireWildcardNSError(t, err)
	})

	t.Run("list-checks-in-state", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/state/any")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.HealthChecksInState(resp, req)
		require.NoError(t, err)

		checks, ok := raw.(structs.HealthChecks)
		require.True(t, ok)
		// web-chk, api-chk, api-proxy-chk
		// test agent nodes serf check
		require.Len(t, checks, 3)

		checkIDs := make(map[structs.CheckID]struct{})
		for _, chk := range checks {
			checkIDs[chk.CompoundCheckID()] = struct{}{}
		}

		expected := map[structs.CheckID]struct{}{
			structs.NewCheckID("web-chk", &acl.EnterpriseMeta{Namespace: "foo"}):       {},
			structs.NewCheckID("api-chk", &acl.EnterpriseMeta{Namespace: "foo"}):       {},
			structs.NewCheckID("api-proxy-chk", &acl.EnterpriseMeta{Namespace: "foo"}): {},
		}

		require.Equal(t, expected, checkIDs)
	})

	t.Run("list-checks-in-state-multi-ns", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/state/any")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.HealthChecksInState(resp, req)
		require.NoError(t, err)

		checks, ok := raw.(structs.HealthChecks)
		require.True(t, ok)
		// foo/web-chk, bar/web-chk, foo/api-chk, foo/api-proxy-chk
		// serf check for test agent in default ns
		require.Len(t, checks, 5)

		checkIDs := make(map[structs.CheckID]struct{})
		for _, chk := range checks {
			checkIDs[chk.CompoundCheckID()] = struct{}{}
		}

		expected := map[structs.CheckID]struct{}{
			structs.NewCheckID(structs.SerfCheckID, nil):                               {},
			structs.NewCheckID("web-chk", &acl.EnterpriseMeta{Namespace: "foo"}):       {},
			structs.NewCheckID("web-chk", &acl.EnterpriseMeta{Namespace: "bar"}):       {},
			structs.NewCheckID("api-chk", &acl.EnterpriseMeta{Namespace: "foo"}):       {},
			structs.NewCheckID("api-proxy-chk", &acl.EnterpriseMeta{Namespace: "foo"}): {},
		}

		require.Equal(t, expected, checkIDs)
	})

	t.Run("list-checks-for-node", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/node/test-node")
		addQueryParam(req, "ns", "bar")

		raw, err := a.srv.HealthNodeChecks(resp, req)
		require.NoError(t, err)

		checks, ok := raw.(structs.HealthChecks)
		require.True(t, ok)
		// bar/web-chk
		require.Len(t, checks, 1)
		require.Equal(t, types.CheckID("web-chk"), checks[0].CheckID)
		require.Equal(t, "bar", checks[0].EnterpriseMeta.Namespace)
	})

	t.Run("list-checks-for-node-multi-ns", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/health/node/test-node")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.HealthNodeChecks(resp, req)
		require.NoError(t, err)

		checks, ok := raw.(structs.HealthChecks)
		require.True(t, ok)
		// foo/web-chk, bar/web-chk, foo/api-chk, foo/api-proxy-chk
		require.Len(t, checks, 4)

		checkIDs := make(map[structs.CheckID]struct{})
		for _, chk := range checks {
			checkIDs[chk.CompoundCheckID()] = struct{}{}
		}

		expected := map[structs.CheckID]struct{}{
			structs.NewCheckID("web-chk", &acl.EnterpriseMeta{Namespace: "foo"}):       {},
			structs.NewCheckID("web-chk", &acl.EnterpriseMeta{Namespace: "bar"}):       {},
			structs.NewCheckID("api-chk", &acl.EnterpriseMeta{Namespace: "foo"}):       {},
			structs.NewCheckID("api-proxy-chk", &acl.EnterpriseMeta{Namespace: "foo"}): {},
		}

		require.Equal(t, expected, checkIDs)
	})
}
