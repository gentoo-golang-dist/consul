//go:build consulent
// +build consulent

package structs

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/dns"
)

func validateSourceIntentionEnterpriseMeta(entMeta, parentEntMeta *acl.EnterpriseMeta) error {
	var (
		ns           = entMeta.NamespaceOrEmpty()
		srcPartition = entMeta.PartitionOrDefault()
		dstPartition = parentEntMeta.PartitionOrDefault()
	)

	if !dns.IsValidLabel(srcPartition) {
		return fmt.Errorf("Partition: %q is not a valid source partition", srcPartition)
	}

	if !dns.IsValidLabel(dstPartition) {
		return fmt.Errorf("Partition: %q is not a valid destination partition", dstPartition)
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
	if strings.ToLower(ns) == acl.DefaultNamespaceName {
		return true
	}
	if ns == WildcardSpecifier {
		return true
	}

	return dns.IsValidLabel(ns)
}

func (s *SourceIntention) validateSamenessGroup() error {
	return nil
}
