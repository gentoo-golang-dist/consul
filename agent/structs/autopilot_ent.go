//go:build consulent
// +build consulent

package structs

import (
	autopilotent "github.com/hashicorp/raft-autopilot-enterprise"
)

func (c *AutopilotConfig) autopilotConfigExt() interface{} {
	return &autopilotent.Config{
		RedundancyZoneTag:       c.RedundancyZoneTag,
		DisableUpgradeMigration: c.DisableUpgradeMigration,
		UpgradeVersionTag:       c.UpgradeVersionTag,
	}
}
