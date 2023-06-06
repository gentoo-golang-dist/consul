//go:build consulent
// +build consulent

package event

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"

	"github.com/hashicorp/go-uuid"
)

type HashFunc func([]byte) []byte

type Salt struct {
	config *SaltConfig
	salt   string
}

// Config is used to parameterize the Salt
type SaltConfig struct {
	// HMAC allows specification of a hash function to use for
	// the HMAC helpers
	HMAC func() hash.Hash
}

// NewSalt creates a new salt based on the configuration
func NewSalt(config *SaltConfig, ac AuditConfig) (*Salt, error) {
	// Setup the configuration
	if config == nil {
		config = &SaltConfig{
			HMAC: sha256.New,
		}
	}

	// Create the salt
	s := &Salt{
		config: config,
		salt:   ac.AuditSalt,
	}

	if s.salt == "" {
		// Generate a new salt
		var err error
		s.salt, err = uuid.GenerateUUID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate uuid: %w", err)
		}
	}

	return s, nil
}

func HMACValue(s *Salt, val string) string {
	hm := hmac.New(s.config.HMAC, []byte(s.salt))
	hm.Write([]byte(val))
	return hex.EncodeToString(hm.Sum(nil))
}

func HMACIdentifiedValue(val string, c AuditConfig) (string, error) {
	s, err := NewSalt(nil, c)
	if err != nil {
		return "", err
	}
	return "hmac_sha256:" + HMACValue(s, val), nil
}
