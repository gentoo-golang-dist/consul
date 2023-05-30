// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package event

import (
	"crypto/sha256"
	"crypto/sha512"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewSalt(t *testing.T) {
	tests := []struct {
		name       string
		saltConfig *SaltConfig
		expected   *Salt
		matchSalt  bool
	}{
		{
			name:       "config is nil",
			saltConfig: nil,
			expected: &Salt{
				config: &SaltConfig{
					HMAC: sha256.New,
				},
			},
		},
		{
			name: "salt config provided with no salt key",
			saltConfig: &SaltConfig{
				HMAC: sha512.New,
			},
			expected: &Salt{
				config: &SaltConfig{
					HMAC: sha512.New,
				},
			},
		},
		{
			name: "salt config provided with salt key",
			saltConfig: &SaltConfig{
				HMAC:    sha512.New,
				SaltKey: "d28fe7f7b038549a358232ffb82fe904b378130b931732b32b58bcbb5220f20d",
			},
			matchSalt: true,
			expected: &Salt{
				config: &SaltConfig{
					HMAC:    sha512.New,
					SaltKey: "d28fe7f7b038549a358232ffb82fe904b378130b931732b32b58bcbb5220f20d",
				},
				salt: "d28fe7f7b038549a358232ffb82fe904b378130b931732b32b58bcbb5220f20d",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := NewSalt(tt.saltConfig)

			require.NoError(t, err)
			if tt.matchSalt {
				require.Equal(t, tt.expected.salt, r.salt)
			}
			require.NotEmpty(t, r.salt)
		})
	}
}

func TestHMACIdentifiedValue(t *testing.T) {
	t.Run("ensure HMAC value is returned with appropriate event type", func(t *testing.T) {
		r, err := HMACIdentifiedValue("test", "audit")

		require.NoError(t, err)
		require.Contains(t, r, "audit:")
	})
}
