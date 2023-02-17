//go:build consulent
// +build consulent

package consul

import (
	"golang.org/x/time/rate"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

const (
	defaultNamespaceReplicationRate                  = 1 // rpcs / sec
	defaultNamespaceReplicationBurst                 = 5
	defaultNamespaceReplicationApplyLimit            = 100        // ops / sec
	defaultNamespaceDeletionRoundRate     rate.Limit = 5.0 / 60.0 // replication rounds per second - 1 round every 5 seconds
)

// NOTE: Many of these configurations are not exposed to users. These are
// configurable and not just constants so that they can be overridden during
// testing to make things converge faster and prevent the tests from taking
// overly long.
type EnterpriseConfig struct {
	// NamespaceReplicationRate is the max number of replication rounds that can
	// be run per second.
	NamespaceReplicationRate int

	// NamespaceReplicationBurst is how many replication rounds can be bursted after a
	// period of idleness
	//
	// Note: Do not set this to zero or it will never run.
	NamespaceReplicationBurst int

	// NamespaceReplicationApply limit is the max number of replication-related
	// apply operations that we allow during a one second period. This is
	// used to limit the amount of Raft bandwidth used for replication.
	NamespaceReplicationApplyLimit int

	// NamespaceDeletionRoundRate is the number of deletion rounds per-second that may
	// be run to handle deferred namespace deletions
	NamespaceDeletionRoundRate rate.Limit

	// NamespaceDeletionRoundBurst is the number of deletion rounds that may be bursted
	// after a period of idleness
	//
	// Note: Do not set this to zero or it will never run.
	NamespaceDeletionRoundBurst int

	// NamespaceDeletionApplyRate is the number of raft applies per second that may be
	// issued to process through deleting namespaces and their associated data
	NamespaceDeletionApplyRate rate.Limit

	// ACLMSPDisableBootstrap is a boolean indicating whether the presence of a
	// service provider token should disable the ACL.Bootstrap RPC endpoint
	ACLMSPDisableBootstrap bool

	// AgentPartition is the partition that this agent is registered into.
	AgentPartition string
}

func DefaultEnterpriseConfig() *EnterpriseConfig {
	return &EnterpriseConfig{
		NamespaceReplicationRate:       defaultNamespaceReplicationRate,
		NamespaceReplicationBurst:      defaultNamespaceReplicationBurst,
		NamespaceReplicationApplyLimit: defaultNamespaceReplicationApplyLimit,
		NamespaceDeletionRoundRate:     defaultNamespaceDeletionRoundRate,
		NamespaceDeletionRoundBurst:    defaultDeletionRoundBurst,
		NamespaceDeletionApplyRate:     defaultDeletionApplyRate,
		ACLMSPDisableBootstrap:         false,
	}
}

func (c *Config) AgentEnterpriseMeta() *acl.EnterpriseMeta {
	return structs.NodeEnterpriseMetaInPartition(acl.PartitionOrDefault(c.AgentPartition))
}
