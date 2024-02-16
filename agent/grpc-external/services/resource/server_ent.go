// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent

package resource

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
)

type Config struct {
	Logger   hclog.Logger
	Registry Registry

	// Backend is the storage backend that will be used for resource persistence.
	Backend     Backend
	ACLResolver ACLResolver
	// TenancyBridge temporarily allows us to use V1 implementations of
	// partitions and namespaces until V2 implementations are available.
	TenancyBridge TenancyBridge

	// UseV2Tenancy is true if the "v2tenancy" experiment is active, false otherwise.
	// Attempts to create v2 tenancy resources (partition or namespace) will fail when the
	// flag is false.
	UseV2Tenancy bool

	// LicenseManager is used to check for feature availability based on the enterprise license.
	LicenseManager LicenseManager
}

//go:generate mockery --name LicenseManager --inpackage --mock-build-tags consulent
type LicenseManager interface {
	// FeatureCheck checks the features are allowed by the license. Returns an error
	// if the feature is not allowed.
	//
	// FeatureCheck will also log a warning, so in some cases the error can be
	// ignored if the desire is to simply log a warning.
	FeatureCheck(feature license.Features, allowPrevious bool, emitLog bool) error
}

// FeatureCheck checks if usage of the resource type is tied to a specific enterprise
// license feature. If the feature is not allowed, an PermissionDenied error is returned.
func (s *Server) FeatureCheck(reg *resource.Registration) error {
	if reg.LicenseFeature == "" {
		return nil
	}

	features, err := license.FeatureFromString(reg.LicenseFeature)
	if err != nil {
		return status.Errorf(codes.Internal, "failed mapping license feature %q to string: %v", reg.LicenseFeature, err)
	}

	if err := s.LicenseManager.FeatureCheck(features, false, true); err != nil {
		return status.Error(codes.PermissionDenied, err.Error())
	}
	return nil
}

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

		// v2 tenancy: <something>/<empty>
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

// checkV2Tenancy returns FailedPrecondition error for the partition and namespace resource types
// when the "v2tenancy" feature flag is not enabled.
func checkV2Tenancy(useV2Tenancy bool, rtype *pbresource.Type) error {
	if (resource.EqualType(rtype, pbtenancy.PartitionType) || resource.EqualType(rtype, pbtenancy.NamespaceType)) && !useV2Tenancy {
		return status.Errorf(codes.FailedPrecondition, "use of v2 partition or namespace resources requires the \"v2tenancy\" feature flag")
	}
	return nil
}
