// +build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func migrateIntentionsToConfigEntries(ixns structs.Intentions) []*structs.ServiceIntentionsConfigEntry {
	return structs.MigrateIntentions(ixns)
}

func (s *Server) filterMigratedLegacyIntentions(entries []structs.ConfigEntry) ([]structs.ConfigEntry, error) {
	// Compile a list of all of the namespaces that actually exist.
	_, namespaces, err := s.fsm.State().NamespaceList(nil)
	if err != nil {
		return nil, err
	}

	validNS := make(map[string]struct{})
	validNS[pbnamespace.DefaultName] = struct{}{}
	validNS[pbnamespace.WildcardName] = struct{}{}
	for _, ns := range namespaces {
		if ns.DeletedAt == nil || ns.DeletedAt.IsZero() {
			validNS[ns.Name] = struct{}{}
		}
	}

	// Only retain those config entries that target actual namespaces.
	out := make([]structs.ConfigEntry, 0, len(entries))
	for _, entry := range entries {
		ns := entry.GetEnterpriseMeta().NamespaceOrDefault()
		if _, exist := validNS[ns]; exist {
			out = append(out, entry)
		}
	}

	return out, nil
}
