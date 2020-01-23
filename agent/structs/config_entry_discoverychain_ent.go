// +build consulent

package structs

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceRouteDestination (mainly the Namespace)
func (dest *ServiceRouteDestination) GetEnterpriseMeta() *EnterpriseMeta {
	if dest == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: dest.Namespace}
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceSplit (mainly the Namespace)
func (split *ServiceSplit) GetEnterpriseMeta() *EnterpriseMeta {
	if split == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: split.Namespace}
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceResolverRedirect (mainly the Namespace)
func (redir *ServiceResolverRedirect) GetEnterpriseMeta() *EnterpriseMeta {
	if redir == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: redir.Namespace}
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the ServiceResolverFailover (mainly the Namespace)
func (failover *ServiceResolverFailover) GetEnterpriseMeta() *EnterpriseMeta {
	if failover == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: failover.Namespace}
}

// GetEnterpriseMeta is used to synthesize the EnterpriseMeta struct from
// fields in the DiscoveryChainRequest (mainly the Namespace)
func (req *DiscoveryChainRequest) GetEnterpriseMeta() *EnterpriseMeta {
	if req == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: req.EvaluateInNamespace}
}

// WithEnterpriseMeta is used to populate the EvaluateInNamespace field
// in the request from an EnterpriseMeta structure.
func (req *DiscoveryChainRequest) WithEnterpriseMeta(entMeta *EnterpriseMeta) {
	if req != nil && entMeta != nil {
		// this will mainly be used coming from the HTTP API and we don't want to
		// default it there.
		req.EvaluateInNamespace = entMeta.Namespace
	}
}
