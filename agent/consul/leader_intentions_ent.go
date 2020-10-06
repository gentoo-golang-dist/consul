// +build consulent

package consul

import "github.com/hashicorp/consul/agent/structs"

func migrateIntentionsToConfigEntries(ixns structs.Intentions) []*structs.ServiceIntentionsConfigEntry {
	return structs.MigrateIntentions(ixns)
}
