// +build consulent

package consul

const (
	defaultNamespaceReplicationRate       = 1 // rpcs / sec
	defaultNamespaceReplicationBurst      = 5
	defaultNamespaceReplicationApplyLimit = 100 // ops / sec
)

type EnterpriseConfig struct {
	// NamespaceReplicationRate is the max number of replication rounds that can
	// be run per second.
	NamespaceReplicationRate int

	// NamespaceReplicationBurst is how many replication rounds can be bursted after a
	// period of idleness
	NamespaceReplicationBurst int

	// NamespaceReplicationApply limit is the max number of replication-related
	// apply operations that we allow during a one second period. This is
	// used to limit the amount of Raft bandwidth used for replication.
	NamespaceReplicationApplyLimit int
}

func DefaultEnterpriseConfig() *EnterpriseConfig {
	return &EnterpriseConfig{
		NamespaceReplicationRate:       defaultNamespaceReplicationRate,
		NamespaceReplicationBurst:      defaultNamespaceReplicationBurst,
		NamespaceReplicationApplyLimit: defaultNamespaceReplicationApplyLimit,
	}
}
