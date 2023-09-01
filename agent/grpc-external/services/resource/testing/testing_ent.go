// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

//go:build consulent
// +build consulent

package testing

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
)

func FillEntMeta(entMeta *acl.EnterpriseMeta) {
	entMeta.Partition = resource.DefaultPartitionName
	entMeta.Namespace = resource.DefaultNamespaceName
}

func FillAuthorizerContext(authzContext *acl.AuthorizerContext) {
	authzContext.Partition = resource.DefaultPartitionName
	authzContext.Namespace = resource.DefaultNamespaceName
}
