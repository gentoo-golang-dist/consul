//go:build consulent
// +build consulent

package api

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuditHash_WithAuditEnabled(t *testing.T) {
	t.Parallel()
	c, s := makeAuditClient(t)
	defer s.Stop()
	op := c.Operator()

	tests := []struct {
		name          string
		req           *AuditHashRequest
		expectedError string
	}{
		{
			name: "return-correct-hash",
			req:  &AuditHashRequest{Input: "test"},
		},
		{
			name:          "no-input-provided",
			req:           &AuditHashRequest{},
			expectedError: "Input must be present",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := op.AuditHash(tt.req, &QueryOptions{Token: "root"})

			if tt.expectedError != "" {
				require.Error(t, err, tt.expectedError)
				require.Empty(t, res)
			} else {
				require.NoError(t, err)
				require.NotEmpty(t, res.Hash)
			}
		})
	}
}

func TestAuditHash_WithAuditDisabled(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	req := &AuditHashRequest{
		Input: "test",
	}
	op := c.Operator()

	t.Run("AuditHash", func(t *testing.T) {
		hash, err := op.AuditHash(req, &QueryOptions{Token: "root"})

		require.Error(t, err, "This endpoint is not available when audit logging is disabled")
		require.Empty(t, hash)
	})
}
