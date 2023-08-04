// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package resource

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

func v2TenancyToV1EntMeta(tenancy *pbresource.Tenancy) *acl.EnterpriseMeta {
	return &acl.EnterpriseMeta{
		Partition: tenancy.Partition,
		Namespace: tenancy.Namespace,
	}
}

func v1EntMetaToV2Tenancy(reg *resource.Registration, entMeta *acl.EnterpriseMeta, tenancy *pbresource.Tenancy) {

	if reg.Scope == resource.ScopePartition && tenancy.Partition == "" {
		tenancy.Partition = entMeta.Partition
		return
	}

	if reg.Scope == resource.ScopeNamespace {
		switch {
		// v2 tenancy: <empty>/<empty>
		//     action: copy both AP/NS from the token's v1 entmeta
		case tenancy.Partition == "" && tenancy.Namespace == "":
			tenancy.Partition = entMeta.Partition
			tenancy.Namespace = entMeta.Namespace

		// v2 tenacy: <something>/<empty>
		//     action: copy the NS from the token only if the token's AP matches that of the request, otherwise set the NS to "default"
		case tenancy.Partition != "" && tenancy.Namespace == "":
			if entMeta.Partition == tenancy.Partition {
				tenancy.Namespace = entMeta.Namespace
			} else {
				tenancy.Namespace = resource.DefaultNamespaceName
			}

		// v2 tenancy: <empty>/<something>
		//     action: copy the AP from the token's v1 entmeta
		case tenancy.Partition == "" && tenancy.Namespace != "":
			tenancy.Partition = entMeta.Partition

		// v2 tenancy: <something>/<something>
		//     action: do nothing
		default:
		}
	}
}
