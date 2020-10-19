package autopilotent

import (
	"time"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/raft"
	ap "github.com/hashicorp/raft-autopilot"
)

type UpgradeStatus string

const (
	// UpgradeIdle is the status when no upgrade is in progress.
	UpgradeIdle UpgradeStatus = "idle"

	// UpgradeAwaitNewVoters is the status when more servers of
	// the target version must be added in order to start the promotion
	// phase of the upgrade
	UpgradeAwaitNewVoters UpgradeStatus = "await-new-voters"

	// UpgradePromoting is the status when autopilot is promoting
	// servers of the target version.
	UpgradePromoting UpgradeStatus = "promoting"

	// UpgradeDemoting is the status when autopilot is demoting
	// servers not on the target version
	UpgradeDemoting UpgradeStatus = "demoting"

	// UpgradeLeaderTransfer is the status when autopilot is transferring
	// leadership from a server running an older version to a server
	// using the target version.
	UpgradeLeaderTransfer UpgradeStatus = "leader-transfer"

	// UpgradeAwaitNewServers is the status when autpilot has finished
	// transferring leadership and has demoted all the other versioned
	// servers but wants to indicate that more target version servers
	// are needed to replace all the existing other version servers.
	UpgradeAwaitNewServers UpgradeStatus = "await-new-servers"

	// UpgradeAwaitServerRemoval is the status when autopilot is waiting
	// for the servers on non-target versions to be removed
	UpgradeAwaitServerRemoval UpgradeStatus = "await-server-removal"

	// UpgradeDisabled is the status when automated ugprades are
	// disabled in the autopilot configuration
	UpgradeDisabled UpgradeStatus = "disabled"
)

type VersionList struct {
	Voters       []raft.ServerID
	NonVoters    []raft.ServerID
	ReadReplicas []raft.ServerID
}

func (v *VersionList) numVoters() int {
	return len(v.Voters)
}

func (v *VersionList) numNonVoters() int {
	return len(v.NonVoters)
}

func (v *VersionList) numReadReplicas() int {
	return len(v.ReadReplicas)
}

func (v *VersionList) numPotentialVoters() int {
	return len(v.NonVoters) + len(v.Voters)
}

func (v *VersionList) numTotal() int {
	return len(v.Voters) + len(v.NonVoters) + len(v.ReadReplicas)
}

type ZoneVersions struct {
	Target VersionList
	Other  VersionList
}

type UpgradeInfo struct {
	Status              UpgradeStatus
	TargetVersion       string
	targetVersionParsed version.Version
	Target              VersionList
	Other               VersionList
	RedundancyZones     map[string]*ZoneVersions
}

func (u *UpgradeInfo) init(conf *ap.Config, state *ap.State, servers map[raft.ServerID]*Server) {
	u.targetVersionParsed = maxUpgradeVersion(servers)
	u.TargetVersion = u.targetVersionParsed.String()

	// put all the servers into the right buckets
	unzoned := u.gatherServerVersions(state, servers)

	// now given all the information we must calculate the overall status of things.
	u.Status = u.calculateStatus(conf, state, unzoned)
}

func (u *UpgradeInfo) gatherServerVersions(state *ap.State, servers map[raft.ServerID]*Server) ZoneVersions {
	var unzoned ZoneVersions
	getZone := func(zoneName string) *ZoneVersions {
		if zoneName == "" {
			return &unzoned
		}

		if u.RedundancyZones == nil {
			u.RedundancyZones = make(map[string]*ZoneVersions)
		}

		zone, ok := u.RedundancyZones[zoneName]
		if !ok {
			zone = &ZoneVersions{}
			u.RedundancyZones[zoneName] = zone
		}

		return zone
	}

	// now that we know the target version we need to put each server into the right bucket(s)
	for id, ext := range servers {
		if ext.upgradeVersionParsed == nil {
			// dont take servers with an unknown version into account
			continue
		}

		srv := state.Servers[id]

		zone := getZone(ext.RedundancyZone)
		var vlist *VersionList
		var zoneList *VersionList

		// this conditional is for determing which version lists to update. We could have
		// inlined the 12 lines instead of capturing pointers to the VersionLists to update
		// but that didn't sit as well with me.
		if ext.upgradeVersionParsed.Equal(&u.targetVersionParsed) {
			vlist = &u.Target
			zoneList = &zone.Target
		} else {
			vlist = &u.Other
			zoneList = &zone.Other
		}

		// bucket this into the target version lists
		if srv.HasVotingRights() {
			vlist.Voters = append(vlist.Voters, id)
			zoneList.Voters = append(zoneList.Voters, id)
		} else if ext.ReadReplica {
			vlist.ReadReplicas = append(vlist.ReadReplicas, id)
			// redundancy zones cannot hold read replicas
		} else {
			vlist.NonVoters = append(vlist.NonVoters, id)
			zoneList.NonVoters = append(zoneList.NonVoters, id)
		}
	}

	// various other routines with the Promoter are going
	// to assume that all these servers are in a sorted state.
	ap.SortServers(u.Target.Voters, state)
	ap.SortServers(u.Target.NonVoters, state)
	ap.SortServers(u.Target.ReadReplicas, state)
	ap.SortServers(u.Other.Voters, state)
	ap.SortServers(u.Other.NonVoters, state)
	ap.SortServers(u.Other.ReadReplicas, state)
	ap.SortServers(unzoned.Target.Voters, state)
	ap.SortServers(unzoned.Target.NonVoters, state)
	ap.SortServers(unzoned.Target.ReadReplicas, state)
	ap.SortServers(unzoned.Other.Voters, state)
	ap.SortServers(unzoned.Other.NonVoters, state)
	ap.SortServers(unzoned.Other.ReadReplicas, state)

	for _, zone := range u.RedundancyZones {
		ap.SortServers(zone.Target.Voters, state)
		ap.SortServers(zone.Target.NonVoters, state)
		ap.SortServers(zone.Target.ReadReplicas, state)
		ap.SortServers(zone.Other.Voters, state)
		ap.SortServers(zone.Other.NonVoters, state)
		ap.SortServers(zone.Other.ReadReplicas, state)
	}

	return unzoned
}

func healthyPotentialVoters(c *ap.Config, s *ap.State, v *VersionList) int {
	now := time.Now()
	minStableDuration := s.ServerStabilizationTime(c)
	count := 0
	for _, id := range v.Voters {
		if srv, ok := s.Servers[id]; ok && srv.Health.IsStable(now, minStableDuration) {
			count++
		}
	}
	for _, id := range v.NonVoters {
		if srv, ok := s.Servers[id]; ok && srv.Health.IsStable(now, minStableDuration) {
			count++
		}
	}
	return count
}

// zoneUpgradeReplacementStatus checks if there are enough Target version
// servers in the zone to replace those running the other version. The first
// bool return indicates there is a healthy potential voter in the zone which
// could be promoted and the second bool indicates that there are enough
// healthy servers in the zone with the target version to replace all the
// servers
func zoneUpgradeReplacementStatus(c *ap.Config, s *ap.State, zone *ZoneVersions) (bool, bool) {
	healthy := healthyPotentialVoters(c, s, &zone.Target)

	// there is nothing here that we could upgrade so we can return early indicating
	// that this zone is not ready for replacement. Note that we don't really care
	// in this case whether there is a voter in this zone currently
	if healthy == 0 {
		return false, false
	}

	if healthy < zone.Other.numPotentialVoters() {
		return true, false
	}

	return true, true
}

func (u *UpgradeInfo) calculateStatus(c *ap.Config, s *ap.State, unzoned ZoneVersions) UpgradeStatus {
	if u.Other.numTotal() == 0 {
		return UpgradeIdle
	}

	leaderOnTarget := false
	for _, id := range u.Target.Voters {
		if id == s.Leader {
			leaderOnTarget = true
			break
		}
	}

	voterReplacement := true
	fullReplacement := true

	// cannot just use zoneUpgradeReplacementStatus as for servers outside of redundancy
	// zones all are either read-replicas or will be voters and the upgrade strategy requires
	// a healthy replacement for every voter instead of just 1 healthy per zone.
	if healthyPotentialVoters(c, s, &unzoned.Target) < unzoned.Other.numVoters() {
		voterReplacement = false
		fullReplacement = false
	} else if unzoned.Target.numTotal() < unzoned.Other.numTotal() {
		fullReplacement = false
	}

	for _, zone := range u.RedundancyZones {
		voter, full := zoneUpgradeReplacementStatus(c, s, zone)
		voterReplacement = voterReplacement && voter
		fullReplacement = fullReplacement && full
	}

	// we don't have the necessary servers to replace the other version servers/voters
	if !voterReplacement {
		if leaderOnTarget {
			return UpgradeAwaitNewServers
		}
		return UpgradeAwaitNewVoters
	}

	// we haven't promoted enough target version voters yet
	if u.Other.numVoters() > u.Target.numVoters() {
		return UpgradePromoting
	}

	// there is only one other version voter left and it has to be the leader
	// that means its time to transfer leadership
	if u.Other.numVoters() == 1 && !leaderOnTarget {
		return UpgradeLeaderTransfer
	}

	// there are still other version voters remaining and we aren't in the leader transfer
	// state and therefore must need to demote some servers
	if u.Other.numVoters() > 0 {
		return UpgradeDemoting
	}

	// we don't have servers to replace all the existing ones so we must wait for more
	if !fullReplacement {
		return UpgradeAwaitNewServers
	}

	// all is well, nothing to demote, all voters are running the new version and there
	// are replacements for all the other version servers. Now its safe to go ahead and
	// remove all the other version servers.
	return UpgradeAwaitServerRemoval
}

func maxUpgradeVersion(servers map[raft.ServerID]*Server) version.Version {
	// figure out what the target version should be
	maxVersion, _ := version.NewVersion("0.0.0")
	for _, srv := range servers {
		if srv.upgradeVersionParsed != nil && srv.upgradeVersionParsed.GreaterThan(maxVersion) {
			maxVersion = srv.upgradeVersionParsed
		}
	}

	return *maxVersion
}
