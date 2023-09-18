//go:build consulent
// +build consulent

package event

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShouldAuditRequestBody(t *testing.T) {
	tests := []struct {
		name          string
		endpoint      string
		method        string
		expectedValue bool
	}{
		{
			name:          "full kv endpoint",
			endpoint:      "/v1/kv",
			method:        "POST",
			expectedValue: false,
		},
		{
			name:          "kv endpoint with id",
			endpoint:      "/v1/kv/some-id",
			method:        "POST",
			expectedValue: false,
		},
		{
			name:          "endpoint not in denylist",
			endpoint:      "/v1/acl/login",
			method:        "POST",
			expectedValue: true,
		},
		{
			name:          "empty endpoint",
			endpoint:      "",
			method:        "POST",
			expectedValue: true,
		},
		{
			name:          "endpoint with method that does not need request body auditing",
			endpoint:      "/v1/acl/login",
			method:        "POST",
			expectedValue: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			r := ShouldAuditRequestBody(tt.endpoint, tt.method)
			require.Equal(t, r, tt.expectedValue)
		})
	}
}

func TestIsDenyListed(t *testing.T) {

	tests := []struct {
		name     string
		endpoint string
		expected bool
	}{
		{
			name:     "sensitive endpoint",
			endpoint: "/v1/kv",
			expected: true,
		},
		{
			name:     "sensitive POST endpoint",
			endpoint: "/v1/kv/1234",
			expected: true,
		},
		{
			name:     "non-sensitive endpoint",
			endpoint: "/v1/acl",
			expected: false,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			r := isDenyListed(tt.endpoint)
			require.Equal(t, tt.expected, r)
		})
	}
}

func TestIsUnredactedField(t *testing.T) {
	tests := []struct {
		name     string
		field    string
		endpoint string
		expected bool
	}{
		{
			name:     "with field not allow listed",
			endpoint: "/v1/acl/policy",
			field:    "randomField",
			expected: false,
		},
		{
			name:     "with allow listed field for long url",
			field:    "Name",
			endpoint: "/v1/acl/policy",
			expected: true,
		},
		{
			name:     "with field allow listed for short url",
			field:    "AuthMethod",
			endpoint: "/v1/acl",
			expected: true,
		},
		{
			name:     "unredacted field in POST endpoint",
			endpoint: "/v1/acl/policy/123445",
			field:    "Name",
			expected: true,
		},
		{
			name:     "globally allowed field",
			endpoint: "/v1/acl/random",
			field:    "Partition",
			expected: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			r := isUnredactedField(tt.field, tt.endpoint)
			require.Equal(t, tt.expected, r)
		})
	}
}
