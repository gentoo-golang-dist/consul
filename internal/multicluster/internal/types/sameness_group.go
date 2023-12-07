// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

package types

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

func RegisterSamenessGroup(r resource.Registry) {
	r.Register(resource.Registration{
		Type:     pbmulticluster.SamenessGroupType,
		Proto:    &pbmulticluster.SamenessGroup{},
		Scope:    resource.ScopePartition,
		Validate: ValidateSamenessGroup,
		ACLs: &resource.ACLHooks{
			Read:  aclReadHookSamenessGroup,
			Write: aclWriteHookSamenessGroup,
			List:  resource.NoOpACLListHook,
		},
	})
}

func aclReadHookSamenessGroup(authorizer acl.Authorizer, authzContext *acl.AuthorizerContext, _ *pbresource.ID, _ *pbresource.Resource) error {
	return authorizer.ToAllowAuthorizer().MeshReadAllowed(authzContext)
}

func aclWriteHookSamenessGroup(authorizer acl.Authorizer, authzContext *acl.AuthorizerContext, _ *pbresource.Resource) error {
	return authorizer.ToAllowAuthorizer().MeshWriteAllowed(authzContext)
}
