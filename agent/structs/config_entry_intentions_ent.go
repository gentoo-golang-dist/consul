// +build consulent

package structs

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func validateSourceIntentionEnterpriseMeta(entMeta, parentEntMeta *EnterpriseMeta) error {
	var (
		ns           = entMeta.NamespaceOrEmpty()
		srcPartition = entMeta.PartitionOrDefault()
		dstPartition = parentEntMeta.PartitionOrDefault()
	)

	// TODO(rb)(partitions): use validateInnerEnterpriseMeta() somewhere

	// NOTE: this executes after Normalize() so we can do direct comparisons
	if srcPartition != dstPartition {
		return fmt.Errorf("Partition: %q does not match current partition %q", srcPartition, dstPartition)
	}

	if !validateSourceIntentionNamespace(ns) {
		return fmt.Errorf("Namespace: %q is not a valid namespace", ns)
	}

	return nil
}

func validateSourceIntentionNamespace(ns string) bool {
	if ns == "" {
		return true
	}
	if strings.ToLower(ns) == pbnamespace.DefaultName {
		return true
	}
	if ns == WildcardSpecifier {
		return true
	}

	return acl.IsValidNamespace(ns)
}
