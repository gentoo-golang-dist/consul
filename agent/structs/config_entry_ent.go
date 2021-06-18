// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/go-multierror"

	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (e *ProxyConfigEntry) validateEnterpriseMeta() error {
	if e.NamespaceOrDefault() != pbnamespace.DefaultName {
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
		case k == "kind" || k == "Kind":
			// The kind field is used to determine the target, but doesn't need
			// to exist on the target.
		default:
			err = multierror.Append(err, fmt.Errorf("invalid config key %q", k))
		}
	}
	return err
}

func validateInnerEnterpriseMeta(inner, outer *EnterpriseMeta) error {
	var (
		innerPartition = inner.PartitionOrDefault()
		outerPartition = outer.PartitionOrDefault()
	)

	// NOTE: this executes after Normalize() so we can do direct comparisons
	if innerPartition != outerPartition {
		return fmt.Errorf("Partition: %q does not match current partition %q", innerPartition, outerPartition)
	}

	return nil
}
