// Copyright (c) HashiCorp, Inc.

//go:build consulent
// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
)

func (e *JWTProviderConfigEntry) validatePartitionAndNamespace() error {
	if e.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return fmt.Errorf("Invalid namespace %q, jwt config entries can only be set in the default namespace", e.Namespace)
	}

	return nil
}
