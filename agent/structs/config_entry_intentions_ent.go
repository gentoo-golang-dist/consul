// +build consulent

package structs

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func validateSourceIntentionEnterpriseMeta(entMeta *EnterpriseMeta) error {
	ns := entMeta.NamespaceOrEmpty()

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
