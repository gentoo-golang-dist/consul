package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pascaldekloe/goe/verify"
)

func TestOperator_SegmentList(t *testing.T) {
	t.Parallel()
	t.Run("only default segment", func(t *testing.T) {
		a := NewTestAgent(t.Name(), nil)
		defer a.Shutdown()

		req, err := http.NewRequest("GET", "/v1/operator/segment/list", nil)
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

	t.Run("several areas", func(t *testing.T) {
		cfg := TestConfig()
		cfg.Segments = []NetworkSegment{
			{
				Name:      "alpha",
				Bind:      "127.0.0.1",
				Advertise: "127.0.0.1",
			},
			{
				Name:      "beta",
				Bind:      "127.0.0.1",
				Advertise: "127.0.0.1",
			},
		}
		a := NewTestAgent(t.Name(), cfg)
		defer a.Shutdown()

		req, err := http.NewRequest("GET", "/v1/operator/segment/list", nil)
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
