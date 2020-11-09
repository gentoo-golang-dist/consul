package autopilotent

import (
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/raft"
	autopilot "github.com/hashicorp/raft-autopilot"
)

//go:generate mockery -all -inpkg -testonly -case snake

type LicensedFeature string

const (
	FeatureRedundancyZones LicensedFeature = "redundancy-zones"
	FeatureReadReplicas    LicensedFeature = "read-replicas"
	FeatureAutoUpgrades    LicensedFeature = "auto-upgrades"
)

const (
	NodeReadReplica    autopilot.NodeType = "read-replica"
	NodeZoneVoter      autopilot.NodeType = "zone-voter"
	NodeZoneExtraVoter autopilot.NodeType = "zone-extra-voter"
	NodeZoneStandby    autopilot.NodeType = "zone-standby"
)

type Server struct {
	ReadReplica          bool
	RedundancyZone       string
	UpgradeVersion       string
	upgradeVersionParsed *version.Version
}

type Zone struct {
	// Servers are all the servers in this redundancy zone kept in sorted order
	Servers []raft.ServerID
	// Voters are all the voters in this redundancy zone kept in sorted order.
	// This should usually be a list of 1 but in some cases we may promote
	// a second server to a voter in the zone.
	Voters           []raft.ServerID
	FailureTolerance int
}

type State struct {
	RedundancyZones            map[string]*Zone
	ReadReplicas               []raft.ServerID
	Upgrade                    UpgradeInfo
	OptimisticFailureTolerance int
}

type Config struct {
	// RedundancyZoneTag is the node tag to use for separating servers into zones.
	// for redundancy. If left blank, this feature will be disabled. (Enterprise-only)
	RedundancyZoneTag string

	// DisableUpgradeMigration will disable Autopilot's upgrade migration
	// strategy of waiting until enough newer-versioned servers have been added to the
	// cluster before promoting them to voters. (Enterprise-only)
	DisableUpgradeMigration bool

	// UpgradeVersionTag is the node tag to use for version info when performing
	// upgrade migrations. If left blank, the application's version will be used.
	// (Enterprise-only)
	UpgradeVersionTag string
}
