// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package resource

import (
	"github.com/hashicorp/consul/acl"
)

func fillEntMeta(entMeta *acl.EnterpriseMeta) {
	entMeta.Partition = "default"
	entMeta.Namespace = "default"
}

func fillAuthorizerContext(authzContext *acl.AuthorizerContext) {
	authzContext.Partition = "default"
	authzContext.Namespace = "default"
}
