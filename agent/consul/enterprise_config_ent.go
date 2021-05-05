// +build consulent

package consul

import (
	"time"

	"golang.org/x/time/rate"
)

const (
	defaultNamespaceReplicationRate       = 1 // rpcs / sec
	defaultNamespaceReplicationBurst      = 5
	defaultNamespaceReplicationApplyLimit = 100 // ops / sec
	defaultLicenseUpdateRate              = 1
	defaultLicenseUpdateBurst             = 1
	defaultLicensePollBaseTime            = 6 * time.Hour
	defaultLicensePollMaxTime             = 24 * time.Hour
	defaultLicenseUpdateBaseTime          = time.Minute
	defaultLicenseUpdateMaxTime           = 20 * time.Minute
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

	// License is the signed license provided to the agent via its configuration
	License string

	// LicenseUpdateRate is how many license updates that will be applied to the license manager
	// per second. This applies only to server agents and client agents use different configuration
	// to control how often they will poll the servers for license updates
	LicenseUpdateRate int

	// LicenseUpdateBurst is how many license updates can be bursted after a period of idleness
	// on the servers. Just like LicenseUpdateRate this only applies to server agents.
	LicenseUpdateBurst int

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

	// ACLMSPDisableBootstrap is a boolean indicating whether the presence of a
	// service provider token should disable the ACL.Bootstrap RPC endpoint
	ACLMSPDisableBootstrap bool
}

func DefaultEnterpriseConfig() *EnterpriseConfig {
	return &EnterpriseConfig{
		NamespaceReplicationRate:       defaultNamespaceReplicationRate,
		NamespaceReplicationBurst:      defaultNamespaceReplicationBurst,
		NamespaceReplicationApplyLimit: defaultNamespaceReplicationApplyLimit,
		NamespaceDeletionRoundRate:     defaultNamespaceDeletionRoundRate,
		NamespaceDeletionRoundBurst:    defaultNamespaceDeletionRoundBurst,
		NamespaceDeletionApplyRate:     defaultNamespaceDeletionApplyRate,
		LicensePollBaseTime:            defaultLicensePollBaseTime,
		LicensePollMaxTime:             defaultLicensePollMaxTime,
		LicenseUpdateBaseTime:          defaultLicenseUpdateBaseTime,
		LicenseUpdateMaxTime:           defaultLicenseUpdateMaxTime,
		LicenseUpdateRate:              defaultLicenseUpdateRate,
		LicenseUpdateBurst:             defaultLicenseUpdateBurst,
		ACLMSPDisableBootstrap:         false,
	}
}
