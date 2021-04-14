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
		name   string
		header map[string][]string
		url    string
		expect string
	}{

		{
			name:   "prefer query param over header",
			header: map[string][]string{"X-Consul-Namespace": {"eng"}},
			url:    "localhost:8500/v1/session/create?ns=ops",
			expect: "ops",
		},
		{
			name:   "use header if no query param",
			header: map[string][]string{"X-Consul-Namespace": {"eng"}},
			url:    "localhost:8500/v1/session/create",
			expect: "eng",
		},
		{
			name:   "use none if neither are present",
			header: map[string][]string{"foo": {"bar"}},
			url:    "localhost:8500/v1/session/create",
			expect: "",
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

		if meta.Namespace != tc.expect {
			t.Fatalf("bad namespace, expected %s, got %s", tc.expect, meta.Namespace)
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
