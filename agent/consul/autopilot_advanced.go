package consul

import (
	"fmt"
	"time"

	"github.com/hashicorp/consul/agent/consul/agent"
	"github.com/hashicorp/consul/agent/consul/structs"
	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/raft"
)

const UpgradeWarnInterval = 30 * time.Second

// autopilotServer is a structure for consolidating autopilot-relevant server information
// for making decisions about promoting non-voters.
type autopilotServer struct {
	raft.Server
	health             *structs.ServerHealth
	version            *version.Version
	designatedNonVoter bool
	redundancyZone     string
}

// AdvancedAutopilot defines a policy for promoting non-voting servers in a way
// that maintains an odd-numbered voter count while respecting configured redundancy
// zones, servers marked non-voter, and any upgrade migrations to perform.
type AdvancedAutopilot struct {
	server *Server

	// metaFn takes a server ID and returns its node metadata, to make this
	// easier to unit test.
	metaFn func(raft.ServerID) (map[string]string, error)

	lastUpgradeTagWarning time.Time
}

func (policy *AdvancedAutopilot) PromoteNonVoters(autopilotConf *structs.AutopilotConfig) error {
	minRaftProtocol, err := ServerMinRaftProtocol(policy.server.LANMembers())
	if err != nil {
		return fmt.Errorf("error getting server raft protocol versions: %s", err)
	}

	// If we don't meet the minimum version for non-voter features, bail early
	if minRaftProtocol < 3 {
		return nil
	}

	future := policy.server.raft.GetConfiguration()
	if err := future.Error(); err != nil {
		return fmt.Errorf("failed to get raft configuration: %v", err)
	}
	raftServers := future.Configuration().Servers

	servers := make(map[raft.ServerID]*autopilotServer)
	zoneVoters := make(map[string]struct{})
	voterCount := 0
	for _, s := range raftServers {
		server := &autopilotServer{}
		server.ID = s.ID
		server.Address = s.Address
		server.Suffrage = s.Suffrage
		server.health = policy.server.getServerHealth(string(s.ID))

		if isVoter(s.Suffrage) {
			voterCount++
		}

		meta, err := policy.metaFn(s.ID)
		if err != nil {
			policy.server.logger.Printf("[ERR] autopilot: error getting node metadata for server id %q: %s", s.ID, err)
		} else {
			if autopilotConf.RedundancyZoneTag != "" {
				zone := meta[autopilotConf.RedundancyZoneTag]
				if zone != "" {
					if isVoter(s.Suffrage) {
						zoneVoters[zone] = struct{}{}
					}
					server.redundancyZone = zone
				}
			}

			if autopilotConf.UpgradeVersionTag != "" {
				raw := meta[autopilotConf.UpgradeVersionTag]
				version, err := version.NewVersion(raw)
				if err != nil {
					policy.server.logger.Printf("[ERR] autopilot: error parsing version for server id %q: %s", s.ID, err)
				} else {
					server.version = version
				}
			}
		}

		servers[s.ID] = server
	}

	// Construct a view of the servers in the cluster
	for _, member := range policy.server.LANMembers() {
		valid, s := agent.IsConsulServer(member)
		if valid {
			server, ok := servers[raft.ServerID(s.ID)]
			if !ok {
				continue
			}

			server.designatedNonVoter = s.NonVoter

			if autopilotConf.UpgradeVersionTag == "" {
				server.version = &s.Build
			}
		}
	}

	// Remove servers with a missing version so it's easier to reason about min/max versions
	// in the cluster
	for id, server := range servers {
		if server.version == nil {
			delete(servers, id)
		}
	}

	// If we have some newer-versioned servers, check to see whether we have enough of
	// them to begin promoting them and demoting old servers. If we don't have any servers
	// with version info, skip this step.
	var migrationInfo migrationInfo
	if !autopilotConf.DisableUpgradeMigration && len(servers) > 0 {
		migrationInfo = computeMigrationInfo(servers)
	} else if len(servers) == 0 && autopilotConf.UpgradeVersionTag != "" {
		// If they defined an upgrade tag but didn't set it, log a warning at a throttled rate
		if time.Now().Sub(policy.lastUpgradeTagWarning) > UpgradeWarnInterval {
			policy.lastUpgradeTagWarning = time.Now()
			policy.server.logger.Println("[WARN] autopilot: UpgradeVersionTag defined but not set for any servers, " +
				"skipping migration check")
		}
	}

	// Find any non-voters eligible for promotion
	var promotions []raft.Server
	for _, server := range servers {
		// Don't promote nodes marked non-voter
		if server.designatedNonVoter {
			continue
		}

		// If this server has been stable and passing for long enough, promote it to a voter
		if !isVoter(server.Suffrage) {
			// If there's already a voter in this node's zone, don't promote it
			if _, hasVoter := zoneVoters[server.redundancyZone]; hasVoter && server.redundancyZone != "" {
				continue
			}

			// If this server's version doesn't match desiredVersion, don't promote it
			if !autopilotConf.DisableUpgradeMigration && !server.version.Equal(migrationInfo.desiredVersion) {
				continue
			}

			// If stable and not a designated non-voter, add it to the eligible list
			if server.health.IsStable(time.Now(), autopilotConf) {
				promotions = append(promotions, server.Server)
				// Mark the zone as having a voter so we don't promote more than one
				// server in this zone.
				if server.redundancyZone != "" {
					zoneVoters[server.redundancyZone] = struct{}{}
				}
			}
		}
	}

	// If we're doing an upgrade, only consider the voter count of servers with desiredVersion when promoting
	if migrationInfo.multipleVersions {
		voterCount = migrationInfo.desiredVersionVoters
	}

	newServers, err := policy.server.handlePromotions(voterCount, promotions)
	if err != nil {
		return err
	}

	// Check for demotions if an upgrade is happening
	if migrationInfo.multipleVersions {
		// Limit demotions to one at a time, don't demote if there's a promotion (to avoid
		// losing leadership too soon), and don't demote anything until enough servers of the
		// desired version have been promoted.
		if len(migrationInfo.demotions) > 0 && !newServers && migrationInfo.desiredVersionVoters >= migrationInfo.oldVoters {
			future := policy.server.raft.DemoteVoter(migrationInfo.demotions[0].ID, 0, 0)
			if err := future.Error(); err != nil {
				return fmt.Errorf("failed to demote raft peer: %v", err)
			}
		}
	}

	return nil
}

// getNodeMeta tries to fetch the node's metadata
func (s *Server) getNodeMeta(id raft.ServerID) (map[string]string, error) {
	state := s.fsm.State()
	_, node, err := state.GetNodeID(types.NodeID(id))
	if err != nil {
		return nil, fmt.Errorf("error retrieving node from state store: %s", err)
	}
	if node == nil {
		return nil, fmt.Errorf("no catalog entry for server ID %q", id)
	}

	return node.Meta, nil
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
		if _, ok := versionCounts[server.version.String()]; ok {
			versionCounts[server.version.String()]++
		} else {
			versionCounts[server.version.String()] = 1
		}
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
		if server.version != nil && isVoter(server.Suffrage) {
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
