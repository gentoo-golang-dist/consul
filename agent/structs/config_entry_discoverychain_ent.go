// +build consulent

package structs

func (dest *ServiceRouteDestination) GetEnterpriseMeta() *EnterpriseMeta {
	if dest == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: dest.Namespace}
}

func (split *ServiceSplit) GetEnterpriseMeta() *EnterpriseMeta {
	if split == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: split.Namespace}
}

func (redir *ServiceResolverRedirect) GetEnterpriseMeta() *EnterpriseMeta {
	if redir == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: redir.Namespace}
}

func (failover *ServiceResolverFailover) GetEnterpriseMeta() *EnterpriseMeta {
	if failover == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: failover.Namespace}
}

func (req *DiscoveryChainRequest) GetEnterpriseMeta() *EnterpriseMeta {
	if req == nil {
		return DefaultEnterpriseMeta()
	}

	return &EnterpriseMeta{Namespace: req.EvaluateInNamespace}
}
