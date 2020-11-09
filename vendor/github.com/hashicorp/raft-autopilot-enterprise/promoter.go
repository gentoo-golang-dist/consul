package autopilotent

import (
	"fmt"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/raft"
	ap "github.com/hashicorp/raft-autopilot"
)

type Delegate interface {
	LicenseCheck(feature LicensedFeature, allowPrevious bool, emitLog bool) error
}

type Option func(*Promoter)

func WithLogger(logger hclog.Logger) Option {
	if logger == nil {
		logger = hclog.NewNullLogger()
	}

	return func(a *Promoter) {
		a.logger = logger.Named("autopilot")
	}
}

type Promoter struct {
	delegate Delegate
	logger   hclog.Logger
}

func NewPromoter(delegate Delegate, options ...Option) (*Promoter, error) {
	if delegate == nil {
		return nil, fmt.Errorf("must provide a non-nil delegate to create the promoter")
	}

	p := &Promoter{
		delegate: delegate,
		logger:   hclog.NewNullLogger(),
	}

	for _, opt := range options {
		opt(p)
	}

	return p, nil
}

// GetServerExt will parse the upgrade version and redundancy zone from the node meta
// and return a PromoterServer struct to be stored by autopilot with the Server.
// This function does not currently check for ReadReplicas
func (p *Promoter) GetServerExt(conf *ap.Config, state *ap.ServerState) interface{} {
	extConf := getConfigExt(p.logger, conf)
	if extConf == nil {
		p.logger.Debug("Missing enterprise autopilot configurations")
		// there nothing to be done without knowing what features should be working
		return nil
	}

	var srvExt Server

	if ext := getServerExt(p.logger, &state.Server); ext != nil {
		// this copies the existing PromoterServer fields from what we grabbed
		// out of the autopilot Server. This is mainly necessary to copy in
		// the ReadReplica status from the existing data. This is due to the
		// fact that in Consul, we determine the nodes redundancy zone and
		// upgrade version from node meta but determine read replica status
		// from serf tags. So we have access to the information at different times
		// Maybe one day we can just advertise the redundancy zone and upgrade
		// version via serf tags and then prepopulate struct instead of
		// needing to have this method pull it after the fact.
		srvExt = *ext
	}

	if srvExt.ReadReplica {
		// check that the feature is licensed
		if p.delegate.LicenseCheck(FeatureReadReplicas, true, true) != nil {
			srvExt.ReadReplica = false
		}
	}

	if !extConf.DisableUpgradeMigration && p.delegate.LicenseCheck(FeatureAutoUpgrades, false, true) == nil {
		// only calculate the upgrade version if auto-upgrades are licensed and enabled
		if vers := p.getUpgradeVersion(extConf, &state.Server); vers != nil {
			srvExt.upgradeVersionParsed = vers
			srvExt.UpgradeVersion = vers.String()
		}
	}

	if extConf.RedundancyZoneTag != "" && p.delegate.LicenseCheck(FeatureRedundancyZones, true, true) == nil {
		// calculate the redundancy zone if enabled and licensed
		srvExt.RedundancyZone = p.getRedundancyZone(extConf, &state.Server)
	}

	return &srvExt
}

func (p *Promoter) getUpgradeVersion(conf *Config, srv *ap.Server) *version.Version {
	vers := srv.Version

	if conf.UpgradeVersionTag != "" {
		if raw, exists := srv.Meta[conf.UpgradeVersionTag]; exists {
			vers = raw
		} else {
			p.logger.Error("UpgradeVersionTag not found in server metadata",
				"id", srv.ID,
				"name", srv.Name,
				"address", srv.Address,
				"upgrade_version_tag", conf.UpgradeVersionTag)
			return nil
		}
	}

	parsed, err := version.NewVersion(vers)
	if err != nil {
		p.logger.Error("error parsing version for server",
			"id", srv.ID,
			"name", srv.Name,
			"address", srv.Address,
			"error", err)
		return nil
	}

	return parsed
}

func (p *Promoter) getRedundancyZone(conf *Config, srv *ap.Server) string {
	if conf.RedundancyZoneTag != "" {
		zone, exists := srv.Meta[conf.RedundancyZoneTag]
		if exists {
			return zone
		}
	}

	return ""
}

// GetStateExt calculates extra state such as the current auto-upgrade status, redundancy zone
// information and groupings as well as the optimistic failure tolerance taking into account
// the enterprise features in use
func (p *Promoter) GetStateExt(c *ap.Config, s *ap.State) interface{} {
	extConf := getConfigExt(p.logger, c)
	if extConf == nil {
		p.logger.Debug("Missing enterprise autopilot configurations")
		return nil
	}

	extServers := make(map[raft.ServerID]*Server)
	var zones map[string]*Zone
	var readReplicas []raft.ServerID

	for id, srv := range s.Servers {
		extSrv := getServerExt(p.logger, &srv.Server)
		if extSrv == nil {
			p.logger.Error("Encountered a server without the correct ext field")
			return nil
		}

		// we are building out a map of the extended info as we will need it later
		// when computing the upgrade status.
		extServers[id] = extSrv

		// record read replicas in the list
		if extSrv.ReadReplica {
			readReplicas = append(readReplicas, id)
		}

		// update the redundancy zone information
		if zoneName := extSrv.RedundancyZone; zoneName != "" {
			// make the map if it didn't exist
			if zones == nil {
				zones = make(map[string]*Zone)
			}
			// get the existing zone configuration or create it
			// if it doesn't exist yet.
			zone, exists := zones[zoneName]
			if !exists {
				zone = &Zone{}
				zones[zoneName] = zone
			}

			// all servers in the zone go into one list
			zone.Servers = append(zone.Servers, id)

			// but only voters go into the second list
			if srv.State == ap.RaftVoter || srv.State == ap.RaftLeader {
				zone.Voters = append(zone.Voters, id)
			}

			// the failure tolerance will be computed after processing all servers
		}
	}

	ap.SortServers(readReplicas, s)

	// compute individual zone failure tolerances
	for _, zone := range zones {
		ap.SortServers(zone.Servers, s)
		ap.SortServers(zone.Voters, s)
		zone.FailureTolerance = p.computeZoneFailureTolerance(s, zone)
	}

	pstate := &State{
		RedundancyZones: zones,
		ReadReplicas:    readReplicas,
		Upgrade: UpgradeInfo{
			Status: UpgradeDisabled,
		},
	}

	if !extConf.DisableUpgradeMigration && p.delegate.LicenseCheck(FeatureAutoUpgrades, false, true) == nil {
		pstate.Upgrade.init(c, s, extServers)
	} else {
		pstate.Upgrade.Status = UpgradeDisabled
	}

	pstate.OptimisticFailureTolerance = p.computeOptimisticFailureTolerance(c, s, extServers)

	return pstate
}

// computZoneFailureTolerance determines the single zone failure tolerance. This is the number of
// nodes which can be lost while still being able to maintain a voter in the zone. This DOES NOT
// care about multiple voters in the zone and will be computed as 1 less than the number of healthy
// servers in the zone.
func (p *Promoter) computeZoneFailureTolerance(state *ap.State, zone *Zone) int {
	// easy case where we don't have a voter so their is no failure tolerance
	if len(zone.Voters) == 0 {
		return 0
	}

	healthy := 0

	for _, id := range zone.Servers {
		if state.Servers[id].Health.Healthy {
			healthy += 1
		}
	}

	if healthy > 0 {
		return healthy - 1
	}

	return 0
}

// computeOptimisticFailureTolerance will determine the clusters overall failure tolerance assuming
// a more optimistic sequence of events where things don't all fail at once. In the event of multiple
// voters failing at once even with redundancy zones enabled, the leader will be unable to promote
// a new server to a voter as the Raft configuration update has the same quorum requirements as
// other writes. So the optimistic scenario is one where a node dies, and autopilot can replace it
// with another standby before a second failure.
func (p *Promoter) computeOptimisticFailureTolerance(conf *ap.Config, state *ap.State, extServers map[raft.ServerID]*Server) int {
	voters := 0
	healthyVoters := 0
	standbys := 0
	for id, srv := range state.Servers {
		// read replicas do not factor into failure tolerances
		if extServers[id].ReadReplica {
			continue
		}

		if srv.State == ap.RaftVoter || srv.State == ap.RaftLeader {
			voters++
			if srv.Health.Healthy {
				healthyVoters++
			}
		} else if srv.State == ap.RaftNonVoter && srv.Health.Healthy {
			standbys++
		}
	}

	requiredQuorum := voters/2 + 1
	tolerance := healthyVoters - requiredQuorum + standbys

	// A negative tolerance means that we don't have enough healthy voters to maintain the quorum.
	// Therefore we are almost certainly going to lose leadership soon and experience an outage.
	// Nothing we can do about that but we don't want to report negative failure tolerances.
	if tolerance < 0 {
		return 0
	}

	return tolerance
}

// GetNodeTypes returns a map of ServerID to NodeType for all the servers which
// should have their NodeType field updated
func (p *Promoter) GetNodeTypes(conf *ap.Config, state *ap.State) map[raft.ServerID]ap.NodeType {
	extConf := getConfigExt(p.logger, conf)
	if extConf == nil {
		p.logger.Debug("Missing enterprise autopilot configurations")
		// there nothing to be done without knowing what features should be working
		return nil
	}

	types := make(map[raft.ServerID]ap.NodeType)

	// loop over the list of all servers assigning some basic state this does not handle redundancy
	// zones but that will be handled with a different sort of loop afterwards
	for id, srv := range state.Servers {
		// this is the default state and may be overridden in this loop and later on.
		types[id] = ap.NodeVoter

		extSrv := getServerExt(p.logger, &srv.Server)
		if extSrv == nil {
			continue
		}

		if extSrv.ReadReplica {
			types[id] = NodeReadReplica
		}
	}

	extState := getStateExt(p.logger, state)
	if extState == nil {
		return types
	}

	for _, zone := range extState.RedundancyZones {
		// The node typing changes depending on whether there are any voters in the zone
		// currently. If there are none then all get typed as NodeZoneVoter to indicate
		// that any of them may become the voter
		if len(zone.Voters) > 0 {
			// initialize all servers to standby status
			for _, id := range zone.Servers {
				types[id] = NodeZoneStandby
			}

			// Mark the first voter as the main voter for this zone.
			types[zone.Voters[0]] = NodeZoneVoter

			// Mark any additional voters as extra. These are ones will be demoted as servers in other
			// zones become healthy again.
			for _, id := range zone.Voters[1:] {
				types[id] = NodeZoneExtraVoter
			}
		} else {
			// In the even of having no healthy voter in the zone all servers are typed as a potential
			// zone voter. The first one to become healthy will be promoted which will then transition
			// the others to standby status
			for _, id := range zone.Servers {
				types[id] = NodeZoneVoter
			}
		}
	}
	if extState.Upgrade.Status != UpgradeDisabled {
		// TODO (mkeeler) we should probably take the actual state into account here to be more
		// accurate. Otherwise we could type things oddly in the middle of an upgrade. As this is
		// purely informational though I think its best left to fixup later.
		for _, zone := range extState.Upgrade.RedundancyZones {
			for _, vlist := range []VersionList{zone.Target, zone.Other} {
				if len(vlist.Voters) > 0 {
					types[vlist.Voters[0]] = NodeZoneVoter

					for _, id := range vlist.Voters[1:] {
						types[id] = NodeZoneExtraVoter
					}

					for _, id := range vlist.NonVoters {
						types[id] = NodeZoneStandby
					}
				} else {
					for _, id := range vlist.NonVoters {
						types[id] = NodeZoneVoter
					}
				}

				if len(vlist.Voters) > 0 {
					types[vlist.Voters[0]] = NodeZoneVoter

					for _, id := range vlist.Voters[1:] {
						types[id] = NodeZoneExtraVoter
					}

					for _, id := range vlist.NonVoters {
						types[id] = NodeZoneStandby
					}
				} else {
					for _, id := range vlist.NonVoters {
						types[id] = NodeZoneVoter
					}
				}
			}
		}
	}

	return types
}

// CalculatePromotionsAndDemotions will calculate the promotions, demotions and leadership changes
// that should occur. This will take into account redundancy zones, auto-upgrades and general
// server stability/healthiness.
func (p *Promoter) CalculatePromotionsAndDemotions(conf *ap.Config, state *ap.State) ap.RaftChanges {
	extState := getStateExt(p.logger, state)
	if extState == nil {
		// no changes to be made as we have no extended state to go off of
		return ap.RaftChanges{}
	}

	now := time.Now()
	minStableDuration := state.ServerStabilizationTime(conf)

	ctx := promotionContext{
		logger:            p.logger,
		now:               now,
		minStableDuration: minStableDuration,
		state:             state,
		extState:          extState,
	}

	return ctx.calculatePromotionsAndDemotions()
}

// FilterFailedServerRemovals implements the autopilot promoter interface. Unlike the standard StablePromoter
// which just lets everything be removed, this version will prevent the last server in a zone from being automatically
// removed. This will help to ensure that the autopilot promotion calculations remain correct. Users can also
// force remove the node and we will not prevent it from being removed due to existing in the raft config
// but not known to the application.
func (p *Promoter) FilterFailedServerRemovals(conf *ap.Config, state *ap.State, failed *ap.FailedServers) *ap.FailedServers {
	extConf := getConfigExt(p.logger, conf)
	if extConf == nil || extConf.RedundancyZoneTag == "" {
		return failed
	}

	extState := getStateExt(p.logger, state)
	if extState == nil || len(extState.RedundancyZones) == 0 {
		return failed
	}

	filtered := ap.FailedServers{
		StaleNonVoters: failed.StaleNonVoters,
		StaleVoters:    failed.StaleVoters,
	}

	zoneSizes := make(map[string]int)
	for zoneName, zone := range extState.RedundancyZones {
		zoneSizes[zoneName] = len(zone.Servers)
	}

	for _, srv := range failed.FailedNonVoters {
		zone := p.getRedundancyZone(extConf, srv)
		if zone == "" {
			filtered.FailedNonVoters = append(filtered.FailedNonVoters, srv)
		} else if zoneSizes[zone]-1 > 0 {
			filtered.FailedNonVoters = append(filtered.FailedNonVoters, srv)
			zoneSizes[zone] -= 1
		} else {
			p.logger.Debug("Preventing removal of last server in redundancy zone", "id", srv.ID, "zone", zone)
		}
	}

	// now filter the voters, we do this after the non voters so that we remove non-voters first and leave the voter
	// hanging around
	for _, srv := range failed.FailedVoters {
		zone := p.getRedundancyZone(extConf, srv)
		if zone == "" {
			filtered.FailedVoters = append(filtered.FailedVoters, srv)
		} else if zoneSizes[zone]-1 > 0 {
			filtered.FailedVoters = append(filtered.FailedVoters, srv)
			zoneSizes[zone] -= 1
		} else {
			p.logger.Debug("Preventing removal of last server in redundancy zone", "id", srv.ID, "zone", zone)
		}
	}

	return &filtered
}
