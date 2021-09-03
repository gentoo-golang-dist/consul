// +build consulent

package agent

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
)

func TestParseEntMeta(t *testing.T) {
	tt := []struct {
		name            string
		header          map[string][]string
		url             string
		expectNS        string
		expectPartition string
	}{

		{
			name:     "namespaces/prefer query param over header",
			header:   map[string][]string{"X-Consul-Namespace": {"eng"}},
			url:      "localhost:8500/v1/session/create?ns=ops",
			expectNS: "ops",
		},
		{
			name:     "namespaces/use header if no query param",
			header:   map[string][]string{"X-Consul-Namespace": {"eng"}},
			url:      "localhost:8500/v1/session/create",
			expectNS: "eng",
		},
		{
			name:     "namespaces/use none if neither are present",
			header:   map[string][]string{"foo": {"bar"}},
			url:      "localhost:8500/v1/session/create",
			expectNS: "",
		},
		{
			name:            "partitions/prefer query param over header",
			header:          map[string][]string{"X-Consul-Partition": {"team_a"}},
			url:             "localhost:8500/v1/session/create?partition=team_b",
			expectPartition: "team_b",
		},
		{
			name:            "partitions/use header if no query param",
			header:          map[string][]string{"X-Consul-Partition": {"team_a"}},
			url:             "localhost:8500/v1/session/create",
			expectPartition: "team_a",
		},
		{
			name:            "partitions/use none if neither are present",
			header:          map[string][]string{"foo": {"bar"}},
			url:             "localhost:8500/v1/session/create",
			expectPartition: "",
		},
	}

	for _, tc := range tt {
		srv := HTTPHandlers{}

		url, err := url.Parse(tc.url)
		if err != nil {
			t.Fatalf("failed to parse test url")
		}
		req := http.Request{
			URL:    url,
			Header: tc.header,
		}
		meta := structs.EnterpriseMeta{}

		srv.parseEntMeta(&req, &meta)

		if meta.Namespace != tc.expectNS {
			t.Fatalf("bad namespace, expected %s, got %s", tc.expectNS, meta.Namespace)
		}

		if meta.Partition != tc.expectPartition {
			t.Fatalf("bad namespace, expected %s, got %s", tc.expectPartition, meta.Partition)
		}
	}
}

// TestWebUIEntEnv is more-or-less a copy of TestEnableWebUI but just
// validates that the plumbing worked for setting the enterprise-only ENV
// variables in the UI.
func TestWebUIEntEnv(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, `
		ui_config {
			enabled = true
		}
	`)
	defer a.Shutdown()

	req, _ := http.NewRequest("GET", "/ui/", nil)
	resp := httptest.NewRecorder()
	a.srv.handler(true).ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code)

	require.Contains(t, resp.Body.String(), `"NamespacesEnabled": true`)
	require.Contains(t, resp.Body.String(), `"PartitionsEnabled": true`)
}

func Test_isMachineEndpoint(t *testing.T) {
	tt := []struct {
		url string
		is  bool
	}{

		{
			url: "http://localhost:8500/v1/session/create?ns=ops",
			is:  false,
		},
		{
			url: "http://localhost:8500/v1/session/create",
			is:  false,
		},
		{
			url: "http://localhost:8500/v1/session/create",
			is:  false,
		},
		{
			url: "http://localhost:8500/v1/session/create?garbage=/status",
			is:  false,
		},
		{
			url: "localhost:8500/v1/status/leader",
			is:  false, // invalid URL because missing scheme (http://), but will be unsafely parsed by url.Parse
		},
		{
			url: "http://localhost:8500/v1/status/peers",
			is:  true,
		},
		{
			url: "http://localhost:8500/v1/status/leader",
			is:  true,
		},
		{
			url: "http://localhost:8500/v1/acl/replication",
			is:  true,
		},
	}

	for _, tc := range tt {
		check := isMachineEndpoint(tc.url)
		if tc.is {
			require.True(t, check, tc.url)
		} else {
			require.False(t, check, tc.url)
		}
	}
}
