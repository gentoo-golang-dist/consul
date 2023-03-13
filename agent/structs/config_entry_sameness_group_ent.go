//go:build consulent
// +build consulent

package structs

import "fmt"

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
	for m := range s.Members {
		if err := s.Members[m].validate(); err != nil {
			return err
		}
	}
	return nil
}

func (m *SamenessGroupMember) validate() error {
	if m == nil {
		return fmt.Errorf("sameness group member is nil")
	}
	// We do not allow referencing peer connections in other partitions.
	if m.Peer != "" && m.Partition != "" {
		return fmt.Errorf("sameness group members cannot specify both partition and peer in the same entry")
	}
	return nil
}
