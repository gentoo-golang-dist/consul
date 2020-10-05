// +build consulent

package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestInternalEndpoints_Enterprise(t *testing.T) {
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

	t.Run("node-dump", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/internal/ui/nodes")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.UINodes(resp, req)
		require.NoError(t, err)

		nodes, ok := raw.(structs.NodeDump)
		require.True(t, ok)
		require.Len(t, nodes, 2)

		nodeMap := make(map[string]*structs.NodeInfo)
		for _, node := range nodes {
			nodeMap[node.Node] = node
		}

		require.Contains(t, nodeMap, "test-node")
		require.Contains(t, nodeMap, a.Config.NodeName)

		// the test agents node doesn't have any services in
		// the foo namespace
		require.Empty(t, nodeMap[a.Config.NodeName].Services)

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

	t.Run("node-dump-multi-ns", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/internal/ui/nodes")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.UINodes(resp, req)
		require.NoError(t, err)

		nodes, ok := raw.(structs.NodeDump)
		require.True(t, ok)
		require.Len(t, nodes, 2)

		nodeMap := make(map[string]*structs.NodeInfo)
		for _, node := range nodes {
			nodeMap[node.Node] = node
		}

		require.Contains(t, nodeMap, "test-node")
		require.Contains(t, nodeMap, a.Config.NodeName)

		// the test agents should have the "consul" service in
		// the default namespace
		require.Len(t, nodeMap[a.Config.NodeName].Services, 1)

		// foo/web, foo/api, foo/api-sidecar-proxy, bar/web
		require.Len(t, nodeMap["test-node"].Services, 4)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "bar"}),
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
		req, resp := newTestRequest(t, "/v1/internal/ui/node/test-node")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.UINodeInfo(resp, req)
		require.NoError(t, err)

		info, ok := raw.(*structs.NodeInfo)
		require.True(t, ok)

		require.Equal(t, "test-node", info.Node)

		// foo/web, foo/api, foo/api-sidecar-proxy, bar/web
		require.Len(t, info.Services, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range info.Services {
			actual = append(actual, svc.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})

	t.Run("node-info-multi-ns", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/internal/ui/node/test-node")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.UINodeInfo(resp, req)
		require.NoError(t, err)

		info, ok := raw.(*structs.NodeInfo)
		require.True(t, ok)
		require.True(t, ok)

		require.Equal(t, "test-node", info.Node)

		// foo/web, foo/api, foo/api-sidecar-proxy, bar/web
		require.Len(t, info.Services, 4)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "bar"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range info.Services {
			actual = append(actual, svc.CompoundServiceID())
		}

		require.ElementsMatch(t, expected, actual)
	})

	t.Run("service-dump", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/internal/ui/services")
		addQueryParam(req, "ns", "foo")

		raw, err := a.srv.UIServices(resp, req)
		require.NoError(t, err)

		services, ok := raw.([]*ServiceListingSummary)
		require.True(t, ok)

		require.Len(t, services, 3)

		expected := []structs.ServiceID{
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range services {
			actual = append(actual, structs.NewServiceID(svc.Name, &svc.EnterpriseMeta))
		}

		require.ElementsMatch(t, expected, actual)
	})

	t.Run("service-dump-multi-ns", func(t *testing.T) {
		req, resp := newTestRequest(t, "/v1/internal/ui/services")
		addQueryParam(req, "ns", "*")

		raw, err := a.srv.UIServices(resp, req)
		require.NoError(t, err)

		services, ok := raw.([]*ServiceListingSummary)
		require.True(t, ok)

		require.Len(t, services, 5)

		expected := []structs.ServiceID{
			structs.ConsulCompoundServiceID,
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("web", &structs.EnterpriseMeta{Namespace: "bar"}),
			structs.NewServiceID("api", &structs.EnterpriseMeta{Namespace: "foo"}),
			structs.NewServiceID("api-sidecar-proxy", &structs.EnterpriseMeta{Namespace: "foo"}),
		}

		var actual []structs.ServiceID
		for _, svc := range services {
			actual = append(actual, structs.NewServiceID(svc.Name, &svc.EnterpriseMeta))
		}

		require.ElementsMatch(t, expected, actual)
	})

}
