// +build consulent

package config

import (
	"github.com/hashicorp/consul/agent/event"
)

type EnterpriseRuntimeConfig struct {
	DNSPreferNamespace bool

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

	// License is the signed license blob to use for this agent
	LicensePath string
}
