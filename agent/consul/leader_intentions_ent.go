//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/dns"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func migrateIntentionsToConfigEntries(ixns structs.Intentions) []*structs.ServiceIntentionsConfigEntry {
	entries := structs.MigrateIntentions(ixns)

	out := make([]*structs.ServiceIntentionsConfigEntry, 0, len(entries))
	for _, entry := range entries {
		// Ensure the destination namespace is valid.
		entryName := entry.NamespaceOrDefault()
		if !dns.IsValidLabel(entryName) && entryName != acl.WildcardName {
			continue
		}

		// Sources just have to be valid
		newSources := make([]*structs.SourceIntention, 0, len(entry.Sources))
		for _, src := range entry.Sources {
			srcName := src.NamespaceOrDefault()
			if dns.IsValidLabel(srcName) || srcName == acl.WildcardName {
				newSources = append(newSources, src)
			}
		}
		entry.Sources = newSources

		if len(entry.Sources) > 0 {
			out = append(out, entry)
		}
	}

	return out
}

func (s *Server) filterMigratedLegacyIntentions(entries []structs.ConfigEntry) ([]structs.ConfigEntry, error) {
	// Compile a list of all of the namespaces that actually exist.
	_, namespaces, err := s.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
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
