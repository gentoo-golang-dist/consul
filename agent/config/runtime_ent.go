// +build consulent

package config

import (
	"github.com/hashicorp/consul/agent/structs"
)

type EnterpriseRuntimeConfig struct {
	DNSPreferNamespace bool

	// ACLServiceProviderTokens are tokens managed service providers
	// use for cluster operations
	//
	// hcl: acl.tokens.managed_service_provider = []structs.ServiceProviderToken
	ACLServiceProviderTokens []structs.ServiceProviderToken
}
