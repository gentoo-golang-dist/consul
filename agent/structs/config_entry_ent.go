// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/agent/agentpb"
)

func (e *ProxyConfigEntry) validateEnterpriseMeta() error {
	if e.NamespaceOrDefault() != agentpb.NamespaceDefaultName {
		return fmt.Errorf("invalid namespace %q, proxy-defaults can only be set globally "+
			"through the default namespace", e.Namespace)
	}

	return nil
}
