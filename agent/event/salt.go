// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package event

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"hash"

	"github.com/hashicorp/errwrap"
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

	//Salt allows specification for key used by hash function
	SaltKey string
}

// NewSalt creates a new salt based on the configuration
func NewSalt(config *SaltConfig) (*Salt, error) {
	// Setup the configuration
	if config == nil {
		config = &SaltConfig{
			HMAC: sha256.New,
		}
	}

	// Create the salt
	s := &Salt{
		config: config,
		salt:   config.SaltKey,
	}

	if s.salt == "" {
		// Generate a new salt
		var err error
		//TODO(roncodingenthusiast): retrieve/persist generated key
		s.salt, err = uuid.GenerateUUID()
		if err != nil {
			return nil, errwrap.Wrapf("failed to generate uuid: {{err}}", err)
		}
	}

	return s, nil
}

func HMACValue(s *Salt, val string) string {
	hm := hmac.New(s.config.HMAC, []byte(s.salt))
	hm.Write([]byte(val))
	return hex.EncodeToString(hm.Sum(nil))
}

func HMACIdentifiedValue(val string, eventType string) (string, error) {
	s, err := NewSalt(nil)
	if err != nil {
		return "", err
	}
	return eventType + ":" + HMACValue(s, val), nil
}
