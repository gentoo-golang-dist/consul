// +build consulent

package config

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-uuid"
)

func (b *Builder) BuildEnterpriseRuntimeConfig(c *Config) (EnterpriseRuntimeConfig, error) {
	entCfg := EnterpriseRuntimeConfig{
		DNSPreferNamespace:       b.boolVal(c.DNS.EnterpriseDNSConfig.PreferNamespace),
		ACLServiceProviderTokens: b.mspTokenVal(c.ACL.Tokens.ManagedServiceProvider),
		ACLMSPDisableBootstrap:   b.boolValWithDefault(c.ACL.MSPDisableBootstrap, false),
	}

	for _, token := range entCfg.ACLServiceProviderTokens {
		if _, err := uuid.ParseUUID(token.SecretID); err != nil {
			return EnterpriseRuntimeConfig{},
				fmt.Errorf("acl.tokens.managed_service_provider contains an invalid UUID: %q", token.SecretID)
		}
	}
	return entCfg, nil
}

func (b *Builder) mspTokenVal(tokens []ServiceProviderToken) []structs.ServiceProviderToken {
	if tokens == nil {
		return []structs.ServiceProviderToken{}
	}

	out := make([]structs.ServiceProviderToken, len(tokens))
	for i, t := range tokens {
		out[i] = structs.ServiceProviderToken{
			AccessorID: b.stringVal(t.AccessorID),
			SecretID:   b.stringVal(t.SecretID),
		}
	}
	return out
}
