// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package resource

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
)

func fillEntMeta(entMeta *acl.EnterpriseMeta) {
	entMeta.Partition = resource.DefaultPartitionName
	entMeta.Namespace = resource.DefaultNamespaceName
}

func fillAuthorizerContext(authzContext *acl.AuthorizerContext) {
	authzContext.Partition = resource.DefaultPartitionName
	authzContext.Namespace = resource.DefaultNamespaceName
}
