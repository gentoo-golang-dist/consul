//go:build consulent
// +build consulent

package config

import (
	"strings"
	"time"

	"github.com/hashicorp/consul/acl"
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

	// AuditRPCEnabled is used to enable rpc logging.
	//
	// hcl: audit = { rpc_enabled = (true|false) }
	AuditRPCEnabled bool

	// AuditSinks is used to provide a collection of audit sinks to the event broker.
	//
	// hcl: audit = { sink "something" = {...} }
	AuditSinks []event.AuditSink

	// License is the signed license blob to use for this agent
	LicensePath string

	// LicensePollBaseTime is the base interval for clients to poll servers for updated
	// licenses. This durattion will be scaled as the number of members in the cluster increases
	LicensePollBaseTime time.Duration
	// LicensePollMaxtime is the max time that clients will poll the servers to check for
	// an updated license
	LicensePollMaxTime time.Duration

	// LicenseUpdateJitterBase is the duration used for calculating the random jitter to wait
	// after a license update event is received before pulling down the new license from the
	// servers
	LicenseUpdateBaseTime time.Duration
	// LicenseUpdateJitterMax is the max time to wait after receiving a license update event
	// before the new license is pulled down from the servers
	LicenseUpdateMaxTime time.Duration

	// Partition is used to register this node into a particular partition
	// (Enterprise-only)
	//
	// hcl: partition = string
	// TODO(partitions): update website
	Partition string
}

func (c *RuntimeConfig) PartitionOrEmpty() string {
	if c == nil || c.Partition == "" {
		return ""
	}

	return strings.ToLower(c.Partition)
}

func (c *RuntimeConfig) PartitionOrDefault() string {
	if c == nil || c.Partition == "" {
		return acl.DefaultPartitionName
	}

	return strings.ToLower(c.Partition)
}
