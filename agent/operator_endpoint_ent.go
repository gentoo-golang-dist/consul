//go:build consulent
// +build consulent

package agent

import (
	api "github.com/hashicorp/consul/api"
	autopilot "github.com/hashicorp/raft-autopilot"
	autopilotent "github.com/hashicorp/raft-autopilot-enterprise"
	"github.com/mitchellh/mapstructure"
)

func autopilotToAPIServerEnterprise(srv *autopilot.ServerState, apiSrv *api.AutopilotServer) {
	// Sometimes the underlying Ext is a *autopilotent.Server (on the leader server). Other
	// times its a map[string]interface{} after getting msgpack encoded/decoded and loosing
	// type information. In either case we can just use mapstructure to fill in the apiSrv
	// fields for us
	mapstructure.Decode(srv.Server.Ext, apiSrv)
}

func autopilotToAPIStateEnterprise(state *autopilot.State, apiState *api.AutopilotState) {
	// The length checks to prevent allocations of slices and maps might seem arbitrary but
	// then help to simplify the test shared with oss. As an added bonus we don't allocated
	// slices to not fill them and to discard due to their emptiness.

	// with no enterprise state we just perform the same behavior as OSS
	if state.Ext == nil {
		apiState.OptimisticFailureTolerance = state.FailureTolerance
		return
	}

	var extState autopilotent.State
	if err := mapstructure.Decode(state.Ext, &extState); err != nil {
		return
	}

	apiState.OptimisticFailureTolerance = extState.OptimisticFailureTolerance

	if len(extState.ReadReplicas) > 0 {
		apiState.ReadReplicas = stringIDs(extState.ReadReplicas)
	}

	if len(extState.RedundancyZones) > 0 {
		apiState.RedundancyZones = make(map[string]api.AutopilotZone)
		for zoneName, zone := range extState.RedundancyZones {
			apiState.RedundancyZones[zoneName] = api.AutopilotZone{
				Servers:          stringIDs(zone.Servers),
				Voters:           stringIDs(zone.Voters),
				FailureTolerance: zone.FailureTolerance,
			}
		}
	}

	if extState.Upgrade.Status != "" {
		apiState.Upgrade = &api.AutopilotUpgrade{
			Status: api.AutopilotUpgradeStatus(extState.Upgrade.Status),
		}

		if extState.Upgrade.Status != autopilotent.UpgradeDisabled {
			apiState.Upgrade.TargetVersion = extState.Upgrade.TargetVersion

			if len(extState.Upgrade.Target.Voters) > 0 {
				apiState.Upgrade.TargetVersionVoters = stringIDs(extState.Upgrade.Target.Voters)
			}
			if len(extState.Upgrade.Target.NonVoters) > 0 {
				apiState.Upgrade.TargetVersionNonVoters = stringIDs(extState.Upgrade.Target.NonVoters)
			}
			if len(extState.Upgrade.Target.ReadReplicas) > 0 {
				apiState.Upgrade.TargetVersionReadReplicas = stringIDs(extState.Upgrade.Target.ReadReplicas)
			}

			if len(extState.Upgrade.Other.Voters) > 0 {
				apiState.Upgrade.OtherVersionVoters = stringIDs(extState.Upgrade.Other.Voters)
			}
			if len(extState.Upgrade.Other.NonVoters) > 0 {
				apiState.Upgrade.OtherVersionNonVoters = stringIDs(extState.Upgrade.Other.NonVoters)
			}
			if len(extState.Upgrade.Other.ReadReplicas) > 0 {
				apiState.Upgrade.OtherVersionReadReplicas = stringIDs(extState.Upgrade.Other.ReadReplicas)
			}

			if len(extState.Upgrade.RedundancyZones) > 0 {
				for zoneName, zone := range extState.Upgrade.RedundancyZones {
					if apiState.Upgrade.RedundancyZones == nil {
						apiState.Upgrade.RedundancyZones = make(map[string]api.AutopilotZoneUpgradeVersions)
					}
					var versions api.AutopilotZoneUpgradeVersions

					if len(zone.Target.Voters) > 0 {
						versions.TargetVersionVoters = stringIDs(zone.Target.Voters)
					}
					if len(zone.Target.NonVoters) > 0 {
						versions.TargetVersionNonVoters = stringIDs(zone.Target.NonVoters)
					}
					if len(zone.Other.Voters) > 0 {
						versions.OtherVersionVoters = stringIDs(zone.Other.Voters)
					}
					if len(zone.Other.NonVoters) > 0 {
						versions.OtherVersionNonVoters = stringIDs(zone.Other.NonVoters)
					}

					apiState.Upgrade.RedundancyZones[zoneName] = versions
				}
			}
		}
	}
}
