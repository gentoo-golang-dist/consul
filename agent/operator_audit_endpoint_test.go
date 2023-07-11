//go:build consulent
// +build consulent

package agent

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	auditConfig = `
		acl {
			enabled = true
			default_policy = "deny"
			tokens = { 
				agent = "53973d5a-8490-aeac-bdc8-751f7f8c4a7c"   
			}
		}
		audit { enabled = true }
	`
	emptyConfig       = ""
	operatorAuditPath = "/v1/operator/audit-hash"
)

// TODO(roncodingenthusiast): add more test cases in a follow up PR
func TestOperator_AuditHash_WrongInpu(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()
	a := NewTestAgent(t, auditConfig)
	defer a.Shutdown()

	t.Run("with wrong input", func(t *testing.T) {
		body := bytes.NewBuffer([]byte(`{"Input": ""}`))
		req, err := http.NewRequest("POST", operatorAuditPath, body)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Equal(t, resp.Body.String(), "Input must be present")
	})
}

func TestOperator_AuditHash_WithAuditDisabled(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()

	t.Run("returns a bad request code", func(t *testing.T) {
		a := NewTestAgent(t, emptyConfig)
		defer a.Shutdown()
		body := bytes.NewBuffer([]byte(`{"Input": "test"}`))
		req, err := http.NewRequest("POST", operatorAuditPath, body)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		resp := httptest.NewRecorder()
		a.srv.h.ServeHTTP(resp, req)

		require.Equal(t, http.StatusBadRequest, resp.Code)
		require.Equal(t, resp.Body.String(), "This endpoint is not available when audit logging is disabled")
	})
}
