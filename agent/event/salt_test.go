//go:build consulent

package event

import (
	"crypto/sha256"
	"testing"

	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/require"
)

var (
	key = "d28fe7f7b038549a358232ffb82fe904b378130b931732b32b58bcbb5220f20d"
)

func TestNewSalt(t *testing.T) {
	logger := hclog.NewInterceptLogger(nil)
	tests := []struct {
		name     string
		sc       *SaltConfig
		ac       AuditConfig
		err      string
		expected *Salt
	}{
		{
			name: "config is nil and audit config has no salt",
			ac:   AuditConfig{Enabled: true, Log: logger},
			sc:   nil,
			err:  "audit log salt is empty",
			expected: &Salt{
				config: &SaltConfig{
					HMAC: sha256.New,
				},
			},
		},
		{
			name: "config is nil and audit config has salt",
			ac:   AuditConfig{Enabled: true, AuditSalt: key, Log: logger},
			sc:   nil,
			expected: &Salt{
				config: &SaltConfig{
					HMAC: sha256.New,
				},
				salt: key,
			},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			r, err := NewSalt(tt.sc, tt.ac)

			if tt.err != "" {
				require.Contains(t, err.Error(), tt.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.expected.salt, r.salt)
		})
	}
}

func TestHMACIdentifiedValue(t *testing.T) {
	ac := AuditConfig{
		Enabled:   true,
		AuditSalt: key,
	}
	t.Run("ensure HMAC value is returned with appropriate event type", func(t *testing.T) {
		r, err := HMACIdentifiedValue("test", ac)

		require.NoError(t, err)
		require.Equal(t, "hmac_sha256:10f930e1ed9f1d42a080fb5865d1582db1f6f17ac8a80cde712c0948f56093ee", r)
	})
}
