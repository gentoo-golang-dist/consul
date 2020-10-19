package autopilotent

import (
	"sort"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/raft"
	ap "github.com/hashicorp/raft-autopilot"
)

type placementVersion int

const (
	placementVersionAny placementVersion = iota
	placementVersionTarget
	placementVersionOther
)

type serverPlacement struct {
	Version placementVersion
	Server  raft.ServerID
}

type voterPlacement struct {
	Zones   map[string][]*serverPlacement
	Unzoned []*serverPlacement
}

type promotionContext struct {
	logger hclog.Logger

	now               time.Time
	minStableDuration time.Duration

	state    *ap.State
	extState *State
}

func (p *promotionContext) calculatePromotionsAndDemotions() ap.RaftChanges {
	return p.calculateRaftChanges(p.calculateDesiredVoterPlacement())
}

func (p *promotionContext) calculateDesiredVoterPlacement() voterPlacement {
	var desiredPlacement voterPlacement

	desiredPlacement.Unzoned = p.calculateUnzonedPlacements()
	desiredPlacement.Zones = p.calculateZonedPlacements()

	return desiredPlacement
}

func (p *promotionContext) calculateUnzonedPlacements() []*serverPlacement {
	unzoned := make([]*serverPlacement, 0)

	// This loop determins the placement of all healthy potential voters that are not in redundancy zones
	// It will take into account how auto-upgrades should promote/demote servers
	for id, srv := range p.state.Servers {
		ext := getServerExt(p.logger, &srv.Server)
		if ext == nil || ext.ReadReplica || ext.RedundancyZone != "" {
			// ext == nil should never happen but just in case we should
			// not crash and so we ignore the server in these calculations.
			//
			// Read replicas and servers in redundancy zones are also ignored
			// because we are only determining placement of unzoned servers.
			continue
		}

		// ignore staging servers as they cannot be voters yet
		if srv.State == ap.RaftStaging {
			continue
		}

		// ignore unstable non-voters as they cannot be candidates for promotion right now
		if srv.State == ap.RaftNonVoter && !p.isStable(&srv.Health) {
			continue
		}

		switch p.extState.Upgrade.Status {
		case UpgradeDisabled:
			unzoned = append(unzoned, &serverPlacement{Version: placementVersionAny, Server: id})
		case UpgradeIdle, UpgradeDemoting, UpgradeAwaitNewServers, UpgradeAwaitServerRemoval, UpgradeLeaderTransfer:
			if ext.upgradeVersionParsed.Equal(&p.extState.Upgrade.targetVersionParsed) {
				unzoned = append(unzoned, &serverPlacement{Version: placementVersionTarget, Server: id})
			} else if srv.State == ap.RaftLeader {
				unzoned = append(unzoned, &serverPlacement{Version: placementVersionOther, Server: id})
			}
		case UpgradeAwaitNewVoters:
			if !ext.upgradeVersionParsed.Equal(&p.extState.Upgrade.targetVersionParsed) {
				unzoned = append(unzoned, &serverPlacement{Version: placementVersionOther, Server: id})
			} else if srv.State == ap.RaftLeader {
				// this state should be impossible but we want to ensure that we don't accidentally demote
				// a leader if it were to somehow get into this state in an unforseen way.
				unzoned = append(unzoned, &serverPlacement{Version: placementVersionTarget, Server: id})
			}
		case UpgradePromoting:
			if ext.upgradeVersionParsed.Equal(&p.extState.Upgrade.targetVersionParsed) {
				unzoned = append(unzoned, &serverPlacement{Version: placementVersionTarget, Server: srv.Server.ID})
			} else if srv.State == ap.RaftLeader || srv.State == ap.RaftVoter {
				// when promoting to a new version we allow any "other" version servers to remain voters but we will not promote them to that state
				// It would just end up with more servers to demote and potentially kick back the auto-upgrade process
				unzoned = append(unzoned, &serverPlacement{Version: placementVersionOther, Server: srv.Server.ID})
			}
		}
	}

	// we keep the placements in sorted order mainly to make tests easier as we can then just take a golden-file
	// based approach to desired placement calculation tests
	sort.Slice(unzoned, func(i, j int) bool {
		placementI := unzoned[i]
		placementJ := unzoned[j]

		if placementI.Version == placementJ.Version {
			return ap.ServerLessThan(placementI.Server, placementJ.Server, p.state)
		}

		return placementI.Version < placementJ.Version
	})

	return unzoned
}

func (p *promotionContext) versionCheck(need placementVersion, have *version.Version) bool {
	switch need {
	case placementVersionTarget:
		return p.extState.Upgrade.targetVersionParsed.Equal(have)
	case placementVersionOther:
		return !p.extState.Upgrade.targetVersionParsed.Equal(have)
	default:
		return true
	}
}

func (p *promotionContext) findServer(placed map[raft.ServerID]string, zone string, version placementVersion) (int, raft.ServerID) {
	// A server is using the following criteria:
	// 1. On the correct version (points = 4)
	// 2. In the correct zone chosen with the following precedence (points = 2)
	// 3. Is already a voter (points = 1)
	//
	// So a voter in the correct zone of the desired version would have a score of 7
	// when all points are added up. During normal healthy operation we will be
	// placing servers with a score of 7. However, during periods of unhealthiness
	// such as when all servers in a redundancy zone are failed we will have to
	// promoter a lower ranked server to take its place. In those cases we just
	// use the scoring as a means of determining closes fit when there is no
	// exact fit possible.

	var bestMatch raft.ServerID
	bestMatchScore := -1

	for id, srv := range p.state.Servers {
		// skip over already placed servers
		if _, used := placed[id]; used {
			continue
		}

		// ignore things in the staging state
		if srv.State == ap.RaftStaging {
			continue
		}

		// skip over unhealthy servers
		if !p.isStable(&srv.Health) {
			continue
		}

		// Now that we are only considering potential servers we need to score
		// them to determine the best fit.
		extSrv := getServerExt(p.logger, &srv.Server)
		if extSrv == nil {
			continue
		}

		//
		score := 0
		if p.versionCheck(version, extSrv.upgradeVersionParsed) {
			score += 4
		}

		if extSrv.RedundancyZone == zone {
			score += 2
		}

		if srv.State == ap.RaftLeader || srv.State == ap.RaftVoter {
			score += 1
		}

		// when the scores are equal we want to defer to the ServerLessThan function to maintain stable voters
		// when at all possible.
		if (score > bestMatchScore) || (score == bestMatchScore && ap.ServerLessThan(id, bestMatch, p.state)) {
			bestMatchScore = score
			bestMatch = srv.Server.ID
		}
	}

	return bestMatchScore, bestMatch
}

func (p *promotionContext) calculateZonedPlacements() map[string][]*serverPlacement {
	// This function will calculate the necessary server placement for redundancy zones by
	// first figuring out all the servers that we want to have around and then finding the best
	// server to put in that place. What servers placements are required depends on the upgrade
	// status in addition to redundandancy zones. A server placement includes a desired version
	// of server that should fill that place. So the first step is to figure out all the placements
	// we need. During this process we attempt to keep the leader around and in some upgrade
	// states we keep all the other version servers around too. So when creating the placement we
	// will in some states go ahead and assign a specific server to that place.
	//
	// After the initial placement creation we look for all placements that do not yet have a server
	// allocated to them. We attempt to find a server that fits from the same zone. If we cannot find
	// a fit from the same zone then we will in with other healthy non-voters from other zones.

	zonePlacements := make(map[string][]*serverPlacement)

	leaderZone := ""
	leaderOnTarget := false

	// first we need to determine if the leader is on the target version of the auto-upgrade
	if ext := getServerExt(p.logger, &(p.state.Servers[p.state.Leader]).Server); ext != nil {
		leaderZone = ext.RedundancyZone

		if p.extState.Upgrade.Status == UpgradeDisabled || ext.upgradeVersionParsed.Equal(&p.extState.Upgrade.targetVersionParsed) {
			leaderOnTarget = true
		}
	}

	// we use this to go ahead and place the leader server
	maybePlaceLeader := func(zone string, onTarget bool) raft.ServerID {
		if zone == leaderZone && onTarget == leaderOnTarget {
			return p.state.Leader
		}
		return ""
	}

	// now we create all of the placements that we will need
	for zoneName, zone := range p.extState.RedundancyZones {
		switch p.extState.Upgrade.Status {
		case UpgradeDisabled:
			// when upgrades are disabled then we only require 1 server from any version in this zone. maybePlaceLeader is used
			// to pre-allocate the id of the server to fill this spot when the leader is in this zone.

			zonePlacements[zoneName] = append(zonePlacements[zoneName], &serverPlacement{Version: placementVersionAny, Server: maybePlaceLeader(zoneName, leaderOnTarget)})
		case UpgradeIdle, UpgradeDemoting, UpgradeAwaitNewServers, UpgradeAwaitServerRemoval, UpgradeLeaderTransfer:
			// when in these states we are expecting the target version servers to be the only ones in the zone. This
			// means we are expecting 1 voter per zone still. However if the leader is not on the target version but
			// in this zone (like during the demotion and leader transfer phased of the upgrade) then we must keep the
			// leader as a voter in the zone too. In that case we will have two voters in this zone, 1 for the leader and
			// another for some arbitrary target version server. If we are in the demoting state and the leader is already
			// on the target version for whatever reason then we will only have 1 voter in the zone but we ensure that
			// it will be the leader by pre-allocating the server.

			id := maybePlaceLeader(zoneName, true)
			if !leaderOnTarget && leaderZone == zoneName {
				// when the leader is not on the target version and we are in these states (demoting mainly) then
				// we should also allow for the leader to remain around
				zonePlacements[zoneName] = append(zonePlacements[zoneName], &serverPlacement{Version: placementVersionOther, Server: p.state.Leader})
			}

			zonePlacements[zoneName] = append(zonePlacements[zoneName], &serverPlacement{Version: placementVersionTarget, Server: id})
		case UpgradeAwaitNewVoters:
			// In this state all voters are on the other version and we are not yet wanting to promote any other version servers.
			// So we only need the single placement and potentially pre-allocating the leader server to it like the previous few
			// cases.

			zonePlacements[zoneName] = append(zonePlacements[zoneName], &serverPlacement{Version: placementVersionOther, Server: maybePlaceLeader(zoneName, true)})
		case UpgradePromoting:
			// this is really the only complicated case where you should have multiple voters in a zone temporarily
			// We will always require 1 voter per-zone of the target version. But we will also allow all healthy
			// voters in the zone to remain. Note that to keep things simpler this case will not attempt to determine
			// how many of those healthy voters in this zone are still needed. Once the target version servers are
			// promoted the other cases will take care of that.

			zonePlacements[zoneName] = append(zonePlacements[zoneName], &serverPlacement{Version: placementVersionTarget})
			for _, id := range zone.Voters {
				srv, ok := p.state.Servers[id]
				if !ok {
					continue
				}

				if !p.isStable(&srv.Health) {
					// ignore unhealthy servers
					continue
				}

				ext := getServerExt(p.logger, &srv.Server)
				if ext == nil {
					continue
				}

				// add a placement for one other version voter if there is one in this zone. If there are multiple voters in this
				// zone then we will pick up on that later. Also of note is that the Voters list for the zone is sorted so that the
				// leader comes first (if the leader is in the zone) followed by voters (ordered by healthiness/stability)
				// followed by non voters (also ordered by healthiness/stability). So there is no need to try and determine if a
				// future server should be the one for this zone and we can break the loop.
				if !ext.upgradeVersionParsed.Equal(&p.extState.Upgrade.targetVersionParsed) {
					zonePlacements[zoneName] = append(zonePlacements[zoneName], &serverPlacement{Version: placementVersionOther, Server: id})
					break
				}
			}
		}
	}

	// now we need to build a map of already placed server ids in order to prevent placing them again
	placed := make(map[raft.ServerID]string)
	for zoneName, zone := range zonePlacements {
		for _, placement := range zone {
			if placement.Server != "" {
				placed[placement.Server] = zoneName
			}
		}
	}

	// place servers into the correct zones. If the best match server is not in the
	// desired zone we ignore it for now because that server might be a more accurate
	// match for another zone.
	for zoneName, zone := range zonePlacements {
		for _, placement := range zone {
			if placement.Server != "" {
				continue
			}

			score, id := p.findServer(placed, zoneName, placement.Version)

			// require a zone match
			if score&2 == 2 {
				placement.Server = id
				placed[id] = zoneName
			}
		}
	}

	// take a second pass and place servers from other zones for
	// a given zone as a backup to make all attempts at keeping
	// the cluster healthy.
	for zoneName, zone := range zonePlacements {
		for _, placement := range zone {
			if placement.Server != "" {
				continue
			}

			_, id := p.findServer(placed, zoneName, placement.Version)

			placement.Server = id
			placed[id] = zoneName
		}
	}

	return zonePlacements
}

func (p *promotionContext) calculateRaftChanges(desired voterPlacement) ap.RaftChanges {
	var changes ap.RaftChanges

	// first we create a map holding all of the ids of the servers we want to be voters
	placedServers := make(map[raft.ServerID]struct{})

	for _, placement := range desired.Unzoned {
		if placement.Server == "" {
			continue
		}
		placedServers[placement.Server] = struct{}{}
	}
	for _, zone := range desired.Zones {
		for _, placement := range zone {
			if placement.Server == "" {
				continue
			}
			placedServers[placement.Server] = struct{}{}
		}
	}

	// now for each one server that should be a voter, check if it already is and
	// mark it for promotion if it is not
	for id := range placedServers {
		if p.state.Servers[id].State == ap.RaftNonVoter {
			changes.Promotions = append(changes.Promotions, id)
		}
	}

	for id, srv := range p.state.Servers {
		if srv.State != ap.RaftLeader && srv.State != ap.RaftVoter {
			continue
		}

		_, found := placedServers[id]
		if !found {
			changes.Demotions = append(changes.Demotions, id)
		}
	}

	if p.extState.Upgrade.Status == UpgradeLeaderTransfer {
		changes.Leader = p.extState.Upgrade.Target.Voters[0]
	}

	// sort these so that our test output is stable
	ap.SortServers(changes.Promotions, p.state)
	ap.SortServers(changes.Demotions, p.state)

	return changes
}

func (p *promotionContext) isStable(h *ap.ServerHealth) bool {
	return h.IsStable(p.now, p.minStableDuration)
}
