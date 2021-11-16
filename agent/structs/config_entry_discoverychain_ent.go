//go:build consulent
// +build consulent

package structs

func mergeMeta(ns string, base *EnterpriseMeta) *EnterpriseMeta {
	if ns == "" {
		return base
	}

	entMeta := NewEnterpriseMetaWithPartition(base.PartitionOrDefault(), ns)
	return &entMeta
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceRouteDestination (mainly the Namespace)
func (dest *ServiceRouteDestination) GetEnterpriseMeta(base *EnterpriseMeta) *EnterpriseMeta {
	if dest == nil {
		return base
	}

	return mergeMeta(dest.Namespace, base)
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceSplit (mainly the Namespace)
func (split *ServiceSplit) GetEnterpriseMeta(base *EnterpriseMeta) *EnterpriseMeta {
	if split == nil {
		return base
	}

	return mergeMeta(split.Namespace, base)
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceResolverRedirect (mainly the Namespace)
func (redir *ServiceResolverRedirect) GetEnterpriseMeta(base *EnterpriseMeta) *EnterpriseMeta {
	if redir == nil {
		return base
	}

	return mergeMeta(redir.Namespace, base)
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceResolverFailover (mainly the Namespace)
func (failover *ServiceResolverFailover) GetEnterpriseMeta(base *EnterpriseMeta) *EnterpriseMeta {
	if failover == nil {
		return base
	}

	return mergeMeta(failover.Namespace, base)
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the DiscoveryChainRequest (mainly the Namespace)
func (req *DiscoveryChainRequest) GetEnterpriseMeta() *EnterpriseMeta {
	if req == nil {
		// we are purposefully not returning DefaultEnterpriseMetaInDefaultPartition() here because
		// this will be defaulted for us in the RPC request based off the token
		// or lack thereof. If we returned the default meta here it would
		// prevent all that other logic from working properly
		return &EnterpriseMeta{}
	}

	entMeta := NewEnterpriseMetaWithPartition(req.EvaluateInPartition, req.EvaluateInNamespace)
	return &entMeta
}

// WithEnterpriseMeta is used to populate the EvaluateInNamespace field
// in the request from an EnterpriseMeta structure.
func (req *DiscoveryChainRequest) WithEnterpriseMeta(entMeta *EnterpriseMeta) {
	if req != nil && entMeta != nil {
		// this will mainly be used coming from the HTTP API and we don't want to
		// default it there.
		req.EvaluateInNamespace = entMeta.Namespace
		req.EvaluateInPartition = entMeta.Partition
	}
}
