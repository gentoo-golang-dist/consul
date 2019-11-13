// +build consulent

package agent

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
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
			name:   "use default if neither are present",
			header: map[string][]string{"foo": {"bar"}},
			url:    "localhost:8500/v1/session/create",
			expect: agentpb.NamespaceDefaultName,
		},
	}

	for _, tc := range tt {
		srv := HTTPServer{}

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
