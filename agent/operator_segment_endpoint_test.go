//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/stretchr/testify/require"
)

func TestOperator_SegmentList(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	t.Run("only default segment", func(t *testing.T) {
		a := NewTestAgent(t, "")
		defer a.Shutdown()

		req, err := http.NewRequest("GET", "/v1/operator/segment", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.OperatorSegmentList(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusOK {
			t.Fatalf("bad code: %d", resp.Code)
		}
		r, ok := obj.([]string)
		if !ok {
			t.Fatalf("unexpected: %T", obj)
		}
		require.Equal(t, []string{""}, r)
	})

	ports := freeport.MustTake(2)
	defer freeport.Return(ports)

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
		                              bind = "127.0.0.1"
		                              advertise = "127.0.0.1"
	                                  port = ` + fmt.Sprintf("%d", ports[0]) + ` },
		                             { name = "beta"
		                              bind = "127.0.0.1"
		                              advertise ="127.0.0.1"
	                                  port = ` + fmt.Sprintf("%d", ports[1]) + `} ]`

	t.Run("several areas", func(t *testing.T) {
		a := NewTestAgent(t, hclConfig)
		defer a.Shutdown()

		req, err := http.NewRequest("GET", "/v1/operator/segment", nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		obj, err := a.srv.OperatorSegmentList(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if resp.Code != http.StatusOK {
			t.Fatalf("bad code: %d", resp.Code)
		}
		r, ok := obj.([]string)
		if !ok {
			t.Fatalf("unexpected: %T", obj)
		}
		require.Equal(t, []string{"", "alpha", "beta"}, r)
	})
}
