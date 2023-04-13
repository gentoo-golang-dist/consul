//go:build consulent
// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/go-multierror"

	"github.com/hashicorp/consul/acl"
)

func (e *ProxyConfigEntry) validateEnterpriseMeta() error {
	if e.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return fmt.Errorf("invalid namespace %q, proxy-defaults can only be set in the default namespace", e.Namespace)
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

func validateInnerEnterpriseMeta(inner, outer *acl.EnterpriseMeta) error {
	var (
		innerPartition = inner.PartitionOrDefault()
		outerPartition = outer.PartitionOrDefault()
	)

	// NOTE: this executes after Normalize() so we can do direct comparisons
	if innerPartition != outerPartition {
		return fmt.Errorf("config-entry in partition %q can not reference services in partition %q", outerPartition, innerPartition)
	}

	return nil
}

func validateExportedServicesName(name string) error {
	if name == "" {
		return fmt.Errorf("Name is required")
	}
	if name == WildcardSpecifier {
		return fmt.Errorf("exported-services Name must be the name of a partition, and not a wildcard")
	}
	return nil
}

func makeEnterpriseConfigEntry(kind, name string) ConfigEntry {
	switch kind {
	case RateLimitIPConfig:
		m := make(map[OperationCategory]*ReadWriteRatesConfig)
		return &RateLimitIPConfigEntry{Name: name, PerCategoryLimits: m}
	default:
		return nil
	}
}
