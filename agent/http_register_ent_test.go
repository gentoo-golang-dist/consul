// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/consul/logger"
)

func TestHTTPAPI_MethodNotAllowed_Ent(t *testing.T) {
	tests := []struct {
		methods, uri string
	}{
		{"GET POST", "/v1/operator/area"},
		{"GET PUT DELETE", "/v1/operator/area/"},
		{"GET", "/v1/operator/area/xxx/members"},
		{"GET", "/v1/operator/segment"},
	}

	a := NewTestAgent(t, t.Name(), `acl_datacenter = "dc1"`)
	a.Agent.LogWriter = logger.NewLogWriter(512)
	defer a.Shutdown()

	all := []string{"GET", "PUT", "POST", "DELETE", "HEAD"}
	client := http.Client{}

	for _, tt := range tests {
		for _, m := range all {
			t.Run(m+" "+tt.uri, func(t *testing.T) {
				uri := fmt.Sprintf("http://%s%s", a.HTTPAddr(), tt.uri)
				req, _ := http.NewRequest(m, uri, nil)
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal("client.Do failed: ", err)
				}

				allowed := strings.Contains(tt.methods, m)
				if allowed && resp.StatusCode == http.StatusMethodNotAllowed {
					t.Fatalf("method allowed: got status code %d want any other code", resp.StatusCode)
				}
				if !allowed && resp.StatusCode != http.StatusMethodNotAllowed {
					t.Fatalf("method not allowed: got status code %d want %d", resp.StatusCode, http.StatusMethodNotAllowed)
				}
			})
		}
	}
}
