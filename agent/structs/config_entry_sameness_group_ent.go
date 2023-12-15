//go:build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/lib/maps"
)

func (s *SamenessGroupConfigEntry) Validate() error {
	if s == nil {
		return fmt.Errorf("config entry is nil")
	}
	if s.Name == "" {
		return fmt.Errorf("sameness groups must have a name defined")
	}
	if !s.EnterpriseMeta.InDefaultNamespace() {
		return fmt.Errorf("sameness groups must reside in the default namespace")
	}

	includesLocal := s.IncludeLocal
	partition := s.EnterpriseMeta.PartitionOrDefault()

	allMembers := s.AllMembers()

	if len(allMembers) == 0 {
		return fmt.Errorf("sameness groups must have at least one member")
	}

	seenMembers := make(map[SamenessGroupMember]struct{})
	for _, member := range allMembers {
		if err := member.validate(); err != nil {
			return err
		}
		if partition == member.Partition {
			includesLocal = true
		}
		if _, ok := seenMembers[member]; ok {
			return fmt.Errorf("sameness group members must be unique")
		}
		seenMembers[member] = struct{}{}
	}

	if !includesLocal {
		return fmt.Errorf("the local partition must be a member of sameness groups")
	}

	return nil
}

func (m *SamenessGroupMember) validate() error {
	if m == nil {
		return fmt.Errorf("sameness group member is nil")
	}

	if m.isEmpty() {
		return fmt.Errorf("sameness group members must specify either partition or peer")
	}

	// We do not allow referencing peer connections in other partitions.
	if m.Peer != "" && m.Partition != "" {
		return fmt.Errorf("sameness group members cannot specify both partition and peer in the same entry")
	}

	return nil
}

func (m *SamenessGroupMember) isEmpty() bool {
	return m.Peer == "" && m.Partition == ""
}

// AllMembers returns the ordered list of sameness group members including the default partition if IncludeLocal is set
func (s *SamenessGroupConfigEntry) AllMembers() []SamenessGroupMember {
	if s == nil {
		return nil
	}

	var members []SamenessGroupMember
	if s.IncludeLocal {
		members = append(members, SamenessGroupMember{Partition: s.PartitionOrDefault()})
	}

	for _, member := range s.Members {
		members = append(members, member)
	}

	return members
}

// RelatedPeers returns all peers that are members of a sameness group config entry.
func (s *SamenessGroupConfigEntry) RelatedPeers() []string {
	if s == nil {
		return nil
	}

	peers := map[string]struct{}{}
	for _, e := range s.AllMembers() {
		if e.Peer != "" {
			peers[e.Peer] = struct{}{}
		}
	}

	return maps.SliceOfKeys(peers)
}

// ToServiceResolverFailoverTargets converts a SamenessGroupConfigEntry into a list of ServiceResolverFailoverTargets
// using the all the members of the SamenessGroupConfigEntry
func (s *SamenessGroupConfigEntry) ToServiceResolverFailoverTargets() []ServiceResolverFailoverTarget {
	if s == nil {
		return nil
	}

	var targets []ServiceResolverFailoverTarget

	for _, m := range s.AllMembers() {
		targets = append(targets, ServiceResolverFailoverTarget{
			Peer:      m.Peer,
			Partition: m.Partition,
		})
	}

	return targets
}

// ToQueryFailoverTargets converts a SamenessGroupConfigEntry into a list of QueryFailoverTarget
// using all the members of the SamenessGroupConfigEntry. If a non-empty namespace is provided
// the namespace will be added to all members.
func (s *SamenessGroupConfigEntry) ToQueryFailoverTargets(namespace string) []QueryFailoverTarget {
	if s == nil {
		return nil
	}

	targets := make([]QueryFailoverTarget, 0)

	// If a namespace is provided, we add the namespace to each target
	for _, m := range s.AllMembers() {
		partition := m.Partition
		if m.Peer != "" {
			partition = s.PartitionOrDefault()
		}
		target := QueryFailoverTarget{
			Peer: m.Peer,
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: partition,
				Namespace: namespace,
			},
		}
		targets = append(targets, target)
	}

	return targets
}
