// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (e *MeshConfigEntry) validateEnterpriseMeta() error {
	if e.NamespaceOrDefault() != pbnamespace.DefaultName {
		return fmt.Errorf("invalid namespace %q, cluster can only be set globally "+
			"through the default namespace", e.Namespace)
	}

	return nil
}
