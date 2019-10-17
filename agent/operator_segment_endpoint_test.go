// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/pascaldekloe/goe/verify"
)

func TestOperator_SegmentList(t *testing.T) {
	t.Parallel()
	t.Run("only default segment", func(t *testing.T) {
		a := NewTestAgent(t, t.Name(), "")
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
		verify.Values(t, "", r, []string{""})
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
		a := NewTestAgent(t, t.Name(), hclConfig)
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
		verify.Values(t, "segments", r, []string{"", "alpha", "beta"})
	})
}
