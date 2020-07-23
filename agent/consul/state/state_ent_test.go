// +build consulent

package state

import (
	"fmt"

	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (s *Store) writeTestEntMeta() error {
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
	return nil
}
