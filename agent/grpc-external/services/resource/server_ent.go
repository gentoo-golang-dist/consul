// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package resource

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func applyTenancyDefaults(reg *resource.Registration, tokenEntMeta *acl.EnterpriseMeta, id *pbresource.ID) error {
	// Delayed validation due to dependency on registration.
	if reg.Scope == resource.ScopePartition && id.Tenancy.Namespace != "" {
		return status.Errorf(codes.InvalidArgument, "partition scoped resource %s cannot have a namespace. got: %s", resource.ToGVK(id.Type), id.Tenancy.Namespace)
	}

	if (reg.Scope == resource.ScopeNamespace || reg.Scope == resource.ScopePartition) && id.Tenancy.Partition == "" {
		id.Tenancy.Partition = tokenEntMeta.Partition
	}

	if reg.Scope == resource.ScopeNamespace && id.Tenancy.Namespace == "" {
		if tokenEntMeta.Partition == id.Tenancy.Partition {
			id.Tenancy.Namespace = tokenEntMeta.Namespace
		} else {
			id.Tenancy.Namespace = acl.DefaultNamespaceName
		}
	}
	return nil
}
