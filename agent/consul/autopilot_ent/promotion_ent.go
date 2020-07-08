// +build consulent

package autopilot_ent

import (
	"fmt"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/consul/autopilot"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/raft"
)

const UpgradeWarnInterval = 30 * time.Second

// autopilotServer is a structure for consolidating autopilot-relevant server information
// for making decisions about promoting non-voters.
type autopilotServer struct {
	raft.Server
	health             *autopilot.ServerHealth
	version            *version.Version
	designatedNonVoter bool
	redundancyZone     string
}

type FeatureChecker func(license.Features, bool, bool) error

// AdvancedPromoter handles the advanced promotion logic for supporting enterprise
// features like redundancy zones and upgrade migrations.
type AdvancedPromoter struct {
	logger   hclog.Logger
	delegate autopilot.Delegate

	// nodeMetaFunc is a function that returns the node meta tag/values for
	// a given raft server ID.
	nodeMetaFunc func(raft.ServerID) (map[string]string, error)

	featureCheck FeatureChecker

	// lastUpgradeTagWarning is the time since the last tag warning.
	lastUpgradeTagWarning time.Time
}

func NewAdvancedPromoter(logger hclog.Logger, delegate autopilot.Delegate, nodeMetaFunc func(raft.ServerID) (map[string]string, error), featureCheck FeatureChecker) *AdvancedPromoter {
	return &AdvancedPromoter{
		logger:       logger.Named(logging.Autopilot),
		delegate:     delegate,
		nodeMetaFunc: nodeMetaFunc,
		featureCheck: featureCheck,
	}
}

// PromoteNonVoters returns promotion info, taking into account redundancy and
// non-voter tags, and carries out any demotions required for upgrade migrations.
func (a *AdvancedPromoter) PromoteNonVoters(conf *autopilot.Config, health autopilot.OperatorHealthReply) ([]raft.Server, error) {
	now := time.Now()
	cView, err := a.computeClusterView(conf, health)
	if err != nil {
		return nil, err
	}

	a.consolidateServerInfo(cView.servers, conf)

	// Remove servers with a missing version so it's easier to reason about min/max versions
	// in the cluster
	for id, server := range cView.servers {
		if server.version == nil {
			delete(cView.servers, id)
		}
	}

	// If we have some newer-versioned servers, check to see whether we have enough of
	// them to begin promoting them and demoting old servers. If we don't have enough servers
	// with version info, skip this step.
	var migrationInfo migrationInfo
	err = a.featureCheck(license.FeatureAutoUpgrades, true, !conf.DisableUpgradeMigration)
	if err == nil && !conf.DisableUpgradeMigration {
		if len(cView.servers) == len(cView.raftServers) {
			migrationInfo = computeMigrationInfo(cView.servers)
		} else if conf.UpgradeVersionTag != "" {
			// If they defined an upgrade tag but didn't set it, log a warning at a throttled rate
			if now.Sub(a.lastUpgradeTagWarning) > UpgradeWarnInterval {
				a.lastUpgradeTagWarning = now
				a.logger.Warn("UpgradeVersionTag defined but not set for all servers, skipping migration check", "upgrade_version_tag", conf.UpgradeVersionTag)
			}
		}
	}

	// Find any non-voters eligible for promotion
	var promotions []raft.Server
	for _, server := range cView.servers {
		// Don't promote nodes marked non-voter
		if server.designatedNonVoter {
			// this will do the check and cause a warning to be emitted if using unlicensed
			a.featureCheck(license.FeatureReadScalability, false, true)
			continue
		}
		// If this server has been stable and passing for long enough, promote it to a voter
		if !autopilot.IsPotentialVoter(server.Suffrage) {
			// If there's already a voter in this node's zone, don't promote it
			if _, hasVoter := cView.zoneVoters[server.redundancyZone]; hasVoter && server.redundancyZone != "" {
				continue
			}

			// If this server's version doesn't match desiredVersion, don't promote it
			if !conf.DisableUpgradeMigration {
				if migrationInfo.desiredVersion != nil && !server.version.Equal(migrationInfo.desiredVersion) {
					continue
				}
			}

			// If stable and not a designated non-voter, add it to the eligible list
			if server.health.IsStable(now, conf) {
				promotions = append(promotions, server.Server)
				// Mark the zone as having a voter so we don't promote more than one
				// server in this zone.
				if server.redundancyZone != "" {
					cView.zoneVoters[server.redundancyZone] = server.ID
				}
			}
		}
	}

	// If we have servers to promote, return early and skip demoting servers this run
	if len(promotions) > 0 {
		return promotions, nil
	}

	if err = a.checkforDemotions(cView, migrationInfo); err != nil {
		return nil, err
	}

	return nil, nil
}

//clusterView contains information on the members of the cluster
type clusterView struct {
	//Servers allows autopilot server information to be found by Raft Server ID
	servers     map[raft.ServerID]*autopilotServer
	raftServers []raft.Server

	//ZoneVoters contain the zone and servers within them
	zoneVoters map[string]raft.ServerID
}

//computeClusterView generates a complete view of the status of the cluster by gather data from Raft and Serf
func (a *AdvancedPromoter) computeClusterView(conf *autopilot.Config, health autopilot.OperatorHealthReply) (clusterView, error) {
	servers := make(map[raft.ServerID]*autopilotServer)
	zoneVoters := make(map[string]raft.ServerID)

	future := a.delegate.Raft().GetConfiguration()
	if err := future.Error(); err != nil {
		return clusterView{}, fmt.Errorf("failed to get raft configuration: %v", err)
	}

	now := time.Now()
	leader := a.delegate.Raft().Leader()

	raftServers := future.Configuration().Servers
	for _, s := range raftServers {
		server := &autopilotServer{}
		server.ID = s.ID
		server.Address = s.Address
		server.Suffrage = s.Suffrage
		server.health = health.ServerHealth(string(s.ID))

		meta, err := a.nodeMetaFunc(s.ID)
		if err != nil {
			a.logger.Error("error getting node metadata for server", "id", s.ID, "error", err)
		} else {
			if conf.RedundancyZoneTag != "" {
				a.featureCheck(license.FeatureRedundancyZone, true, true)
				zone := meta[conf.RedundancyZoneTag]
				if zone != "" {
					if autopilot.IsPotentialVoter(s.Suffrage) && server.health.IsStable(now, conf) {
						// Mark this server as the voter for the zone, overriding the previous server
						// if this is the leader so that we don't demote the leader during the redundancy
						// zone check later.
						if _, ok := zoneVoters[zone]; !ok || s.Address == leader {
							zoneVoters[zone] = s.ID
						}
					}
					server.redundancyZone = zone
				}
			}

			if conf.UpgradeVersionTag != "" {
				raw, exists := meta[conf.UpgradeVersionTag]
				if exists {
					version, err := version.NewVersion(raw)
					if err != nil {
						a.logger.Error("error parsing version for server", "id", s.ID, "error", err)
					} else {
						server.version = version
					}
				} else {
					a.logger.Error("UpgradeVersionTag not found in config meta block", "upgrade_version_tag", conf.UpgradeVersionTag)
				}
			}
		}

		servers[s.ID] = server
	}
	return clusterView{
		servers:     servers,
		raftServers: raftServers,
		zoneVoters:  zoneVoters,
	}, nil
}

// Construct a view of the servers in the cluster by checking the Server tags in Serf and
// then set appropriate tags and information
func (a *AdvancedPromoter) consolidateServerInfo(servers map[raft.ServerID]*autopilotServer, conf *autopilot.Config) {
	for _, member := range a.delegate.SerfLAN().Members() {
		serverInfo, err := a.delegate.IsServer(member)
		if err != nil || serverInfo == nil {
			continue
		}

		server, ok := servers[raft.ServerID(serverInfo.ID)]
		if !ok {
			continue
		}

		if conf.UpgradeVersionTag == "" {
			server.version = &serverInfo.Build
		}
		// Set as non-designated voter while we have view of individual members
		_, server.designatedNonVoter = member.Tags["nonvoter"]
	}
}

// Check for demotions if an upgrade is happening
func (a *AdvancedPromoter) checkforDemotions(cView clusterView, migrationInfo migrationInfo) error {
	if migrationInfo.multipleVersions {
		// Limit demotions to one at a time, don't demote if there's a promotion (to avoid
		// losing leadership too soon), and don't demote anything until enough servers of the
		// desired version have been promoted.
		if len(migrationInfo.demotions) > 0 && migrationInfo.desiredVersionVoters >= migrationInfo.oldVoters {
			future := a.delegate.Raft().DemoteVoter(migrationInfo.demotions[0].ID, 0, 0)
			if err := future.Error(); err != nil {
				return fmt.Errorf("failed to demote raft peer: %v", err)
			}
		}
	} else {
		// If there's nothing to promote and no migration, check for any extra voters in
		// redundancy zones that can be demoted to maintain one voter per zone.
		for _, server := range cView.servers {
			if server.Suffrage == raft.Voter && server.redundancyZone != "" && cView.zoneVoters[server.redundancyZone] != server.ID {
				a.logger.Info("Demoting extra server %q in redundancy zone %q", server.ID, server.redundancyZone)
				future := a.delegate.Raft().DemoteVoter(server.ID, 0, 0)
				if err := future.Error(); err != nil {
					return fmt.Errorf("failed to demote raft peer: %v", err)
				}
			}
		}
	}
	return nil
}

// migrationInfo contains info about the versions of the current server cluster
type migrationInfo struct {
	// desiredVersion is the Consul version autopilot is currently trying to migrate to, if applicable
	desiredVersion *version.Version

	// oldVoters is the count of voting servers not running desiredVersion
	oldVoters int

	// desiredVersionVoters is the count of voting servers running desiredVersion
	desiredVersionVoters int

	// multipleVersions is true if multiple versions of Consul are present in the cluster,
	// which makes us eligible for an upgrade migration scenario
	multipleVersions bool

	// demotions is the list of old voting servers that can be demoted after the migration
	demotions []raft.Server
}

// computeMigrationInfo takes the current servers autopilot is managing and returns
// version voter counts, the desired version, and any voter demotions
func computeMigrationInfo(servers map[raft.ServerID]*autopilotServer) migrationInfo {
	// Compute the minimum and maximum present versions in the cluster
	maxVersion, _ := version.NewVersion("0.0.0")
	versionCounts := make(map[string]int)
	for _, server := range servers {
		if server.version.GreaterThan(maxVersion) {
			maxVersion = server.version
		}
		versionCounts[server.version.String()]++
	}

	// Compute the desired version based on the version with the most servers,
	// preferring the higher version in a tie
	desiredVersion := maxVersion
	desiredVersionCount := versionCounts[maxVersion.String()]
	for ver, count := range versionCounts {
		if count > desiredVersionCount {
			desiredVersion, _ = version.NewVersion(ver)
			desiredVersionCount = count
		}
	}

	// Get any demotions and version voter counts
	var demotions []raft.Server
	oldVoters := 0
	desiredVersionVoters := 0
	for _, server := range servers {
		if server.version != nil && autopilot.IsPotentialVoter(server.Suffrage) {
			if !server.version.Equal(desiredVersion) {
				// Add old voters to demotions for when we finish promoting new servers
				oldVoters++
				demotions = append(demotions, server.Server)
			} else {
				desiredVersionVoters++
			}
		}
	}

	return migrationInfo{
		desiredVersion:       desiredVersion,
		oldVoters:            oldVoters,
		desiredVersionVoters: desiredVersionVoters,
		multipleVersions:     desiredVersionCount != len(servers),
		demotions:            demotions,
	}
}
