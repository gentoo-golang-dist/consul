// +build consulent

package structs

import (
	"fmt"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/go-multierror"
)

func (e *ProxyConfigEntry) validateEnterpriseMeta() error {
	if e.NamespaceOrDefault() != agentpb.NamespaceDefaultName {
		return fmt.Errorf("invalid namespace %q, proxy-defaults can only be set globally "+
			"through the default namespace", e.Namespace)
	}

	return nil
}

func validateUnusedKeys(unused []string) error {
	var err error

	for _, k := range unused {
		switch {
		case k == "CreateIndex" || k == "ModifyIndex":
		default:
			err = multierror.Append(err, fmt.Errorf("invalid config key %q", k))
		}
	}
	return err
}
