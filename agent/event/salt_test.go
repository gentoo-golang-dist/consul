//go:build consulent
// +build consulent

package event

import (
	"crypto/sha256"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	key = "d28fe7f7b038549a358232ffb82fe904b378130b931732b32b58bcbb5220f20d"
)

func TestNewSalt(t *testing.T) {
	ac := AuditConfig{AuditSalt: key}
	tests := []struct {
		name      string
		sc        *SaltConfig
		ac        AuditConfig
		expected  *Salt
		matchSalt bool
	}{
		{
			name: "config is nil and audit config has no salt",
			ac:   AuditConfig{},
			sc:   nil,
			expected: &Salt{
				config: &SaltConfig{
					HMAC: sha256.New,
				},
			},
		},
		{
			name: "config is nil and audit config has salt",
			ac:   AuditConfig{AuditSalt: key},
			sc:   nil,
			expected: &Salt{
				config: &SaltConfig{
					HMAC: sha256.New,
				},
				salt: key,
			},
			matchSalt: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := NewSalt(tt.sc, ac)

			require.NoError(t, err)
			if tt.matchSalt {
				require.Equal(t, tt.expected.salt, r.salt)
			}
			require.NotEmpty(t, r.salt)
		})
	}
}

func TestHMACIdentifiedValue(t *testing.T) {
	ac := AuditConfig{
		AuditSalt: key,
	}
	t.Run("ensure HMAC value is returned with appropriate event type", func(t *testing.T) {
		r, err := HMACIdentifiedValue("test", ac)

		require.NoError(t, err)
		require.Equal(t, "hmac_sha256:3d81bce3a3f353f4e2c2245845af4751eee66a4616a5b657a6c779ebd61a9e86", r)
	})
}
