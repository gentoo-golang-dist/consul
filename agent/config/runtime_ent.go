// +build consulent

package config

import (
	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/structs"
)

type EnterpriseRuntimeConfig struct {
	DNSPreferNamespace bool

	// ACLServiceProviderTokens are tokens managed service providers
	// use for cluster operations
	//
	// hcl: acl.tokens.managed_service_provider = []structs.ServiceProviderToken
	ACLServiceProviderTokens []structs.ServiceProviderToken

	// ACLMSPDisableBootstrap is a boolean indicating whether the presence of a
	// service provider token should disable the ACL.Bootstrap RPC endpoint
	ACLMSPDisableBootstrap bool
	// AuditEnabled is used to enable audit logging.
	//
	// hcl: audit = { enabled = (true|false) }
	AuditEnabled bool

	// AuditSinks is used to provide a collection of audit sinks to the event broker.
	//
	// hcl: audit = { sink "something" = {...} }
	AuditSinks []event.AuditSink
}
