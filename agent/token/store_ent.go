//go:build consulent
// +build consulent

package token

import (
	"crypto/subtle"

	"github.com/hashicorp/consul/agent/structs"
)

const (
	TokenKindMSP TokenKind = 128
)

type EnterpriseConfig struct {
	ACLServiceProviderTokens []structs.ServiceProviderToken
}

type enterpriseTokens struct {
	// serviceProviderTokens are special tokens loaded from config
	// that provide cluster management access to managed service providers.
	// This map maps the secret ID to accessor ID to facilitate accessor ID lookups.
	serviceProviderTokens []structs.ServiceProviderToken
}

// UpdateServiceProviderTokens replaces the current service provider tokens in the store
func (t *Store) UpdateServiceProviderTokens(tokens []structs.ServiceProviderToken) {
	t.l.Lock()

	t.serviceProviderTokens = tokens
	t.sendNotificationLocked(TokenKindAgent, TokenKindMSP)
	t.l.Unlock()
}

// ServiceProviderToken returns the managed service provider token.
func (t *Store) ServiceProviderTokens() []structs.ServiceProviderToken {
	t.l.RLock()
	defer t.l.RUnlock()

	return t.serviceProviderTokens
}

// GetServiceProviderToken fetches an MSP token by secret ID
func (t *Store) GetServiceProviderToken(token string) *structs.ServiceProviderToken {
	t.l.RLock()
	defer t.l.RUnlock()

	if token == "" {
		return nil
	}

	for _, spToken := range t.serviceProviderTokens {
		if subtle.ConstantTimeCompare([]byte(token), []byte(spToken.SecretID)) == 1 {
			return &spToken
		}
	}
	return nil
}

// enterpriseAgentToken is an internal helper to retrieve an enterprise specific token
// to use as the agent token. This function assumes the stores lock is already held.
func (t *Store) enterpriseAgentToken() string {
	if len(t.serviceProviderTokens) < 1 {
		return ""
	}

	return t.serviceProviderTokens[0].SecretID
}

// loadEnterpriseTokens will load all static enterprise specific tokens
// into the token store
func loadEnterpriseTokens(store *Store, cfg Config) {
	store.UpdateServiceProviderTokens(cfg.EnterpriseConfig.ACLServiceProviderTokens)
}
