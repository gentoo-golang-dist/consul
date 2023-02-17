//go:build consulent
// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func (s *Store) writeTestEntMeta() error {
	return s.writeTestEntMetaWithArgs(false)
}

func (s *Store) writeTestEntMetaNoPartitions() error {
	return s.writeTestEntMetaWithArgs(true)
}

func (s *Store) writeTestEntMetaWithArgs(skipPartitions bool) error {
	if !skipPartitions {
		// Insert the default Partition
		err := s.PartitionWrite(0, &pbpartition.Partition{Name: pbpartition.DefaultName})
		if err != nil {
			return fmt.Errorf("failed to write 'default' partition")
		}

		err = s.PartitionWrite(0, &pbpartition.Partition{Name: "foo-part"})
		if err != nil {
			return fmt.Errorf("failed to write 'default' partition")
		}
	}

	// Insert the default Namespace
	err := s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "default"}, true)
	if err != nil {
		return fmt.Errorf("failed to write 'default' ns")
	}

	// Insert a test Namespace
	err = s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "foo"}, true)
	if err != nil {
		return fmt.Errorf("failed to write 'foo' ns")
	}

	if !skipPartitions {
		// Insert a test Namespace
		err = s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "default", Partition: "foo-part"}, true)
		if err != nil {
			return fmt.Errorf("failed to write 'foo' ns")
		}

		// Insert a test Namespace
		err = s.NamespaceWrite(0, &pbnamespace.Namespace{Name: "foo", Partition: "foo-part"}, true)
		if err != nil {
			return fmt.Errorf("failed to write 'foo' ns")
		}
	}
	return nil
}
