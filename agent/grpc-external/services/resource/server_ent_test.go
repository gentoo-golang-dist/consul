// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package resource

import "github.com/hashicorp/consul/acl"

func fillEntMeta(entMeta *acl.EnterpriseMeta) {
	entMeta.Partition = acl.DefaultPartitionName
	entMeta.Namespace = acl.DefaultNamespaceName
}

func fillAuthorizerContext(authzContext *acl.AuthorizerContext) {
	authzContext.Partition = acl.DefaultPartitionName
	authzContext.Namespace = acl.DefaultNamespaceName
}
