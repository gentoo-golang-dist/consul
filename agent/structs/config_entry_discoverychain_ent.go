//go:build consulent
// +build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/lib/maps"
)

func mergeMeta(ns string, partition string, base *acl.EnterpriseMeta) *acl.EnterpriseMeta {
	if ns == "" && partition == "" {
		return base
	}
	entMeta := acl.NewEnterpriseMetaWithPartition(partition, ns)
	entMeta.Merge(base)
	return &entMeta
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceRouteDestination.
func (dest *ServiceRouteDestination) GetEnterpriseMeta(base *acl.EnterpriseMeta) *acl.EnterpriseMeta {
	if dest == nil {
		return base
	}

	return mergeMeta(dest.Namespace, dest.Partition, base)
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceSplit.
func (split *ServiceSplit) GetEnterpriseMeta(base *acl.EnterpriseMeta) *acl.EnterpriseMeta {
	if split == nil {
		return base
	}

	return mergeMeta(split.Namespace, split.Partition, base)
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceResolverRedirect.
func (redir *ServiceResolverRedirect) GetEnterpriseMeta(base *acl.EnterpriseMeta) *acl.EnterpriseMeta {
	if redir == nil {
		return base
	}

	return mergeMeta(redir.Namespace, redir.Partition, base)
}

// ValidateEnterprise validates that enterprise fields are only set
// with enterprise binaries.
func (redir *ServiceResolverRedirect) ValidateEnterprise() error {
	return nil
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceResolverFailover.
func (failover *ServiceResolverFailover) GetEnterpriseMeta(base *acl.EnterpriseMeta) *acl.EnterpriseMeta {
	if failover == nil {
		return base
	}

	return mergeMeta(failover.Namespace, base.PartitionOrDefault(), base)
}

// ValidateEnterprise validates that enterprise fields are only set
// with enterprise binaries.
func (redir *ServiceResolverFailover) ValidateEnterprise() error {
	return nil
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceResolverFailoverTarget
func (target *ServiceResolverFailoverTarget) GetEnterpriseMeta(base *acl.EnterpriseMeta) *acl.EnterpriseMeta {
	if target == nil {
		return base
	}

	return mergeMeta(target.Namespace, target.Partition, base)
}

// ValidateEnterprise validates that enterprise fields are only set
// with enterprise binaries.
func (redir *ServiceResolverFailoverTarget) ValidateEnterprise() error {
	return nil
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the DiscoveryChainRequest.
func (req *DiscoveryChainRequest) GetEnterpriseMeta() *acl.EnterpriseMeta {
	if req == nil {
		// we are purposefully not returning DefaultEnterpriseMetaInDefaultPartition() here because
		// this will be defaulted for us in the RPC request based off the token
		// or lack thereof. If we returned the default meta here it would
		// prevent all that other logic from working properly
		return &acl.EnterpriseMeta{}
	}

	entMeta := acl.NewEnterpriseMetaWithPartition(req.EvaluateInPartition, req.EvaluateInNamespace)
	return &entMeta
}

// WithEnterpriseMeta is used to populate the EvaluateInNamespace field
// in the request from an EnterpriseMeta structure.
func (req *DiscoveryChainRequest) WithEnterpriseMeta(entMeta *acl.EnterpriseMeta) {
	if req != nil && entMeta != nil {
		// this will mainly be used coming from the HTTP API and we don't want to
		// default it there.
		req.EvaluateInNamespace = entMeta.Namespace
		req.EvaluateInPartition = entMeta.Partition
	}
}

// ValidateEnterprise validates that enterprise fields are only set
// with enterprise binaries.
func (f *ServiceResolverFailoverPolicy) ValidateEnterprise() error {
	return nil
}

// RelatedSamenessGroups returns all sameness groups referenced by the
// service resolver.
func (e *ServiceResolverConfigEntry) RelatedSamenessGroups() []string {
	samenessGroups := make(map[string]struct{})

	if r := e.Redirect; r != nil && r.SamenessGroup != "" {
		samenessGroups[r.SamenessGroup] = struct{}{}
	}

	for _, f := range e.Failover {
		if f.SamenessGroup != "" {
			samenessGroups[f.SamenessGroup] = struct{}{}
		}
	}

	return maps.SliceOfKeys(samenessGroups)
}

func (pbl *ServiceResolverPrioritizeByLocality) validate() error {
	if pbl == nil {
		return nil
	}

	switch pbl.Mode {
	case "":
	case "none":
	case "failover":
	default:
		return fmt.Errorf("Prioritize-by-locality mode must be one of '', 'none', or 'failover'")
	}
	return nil
}
