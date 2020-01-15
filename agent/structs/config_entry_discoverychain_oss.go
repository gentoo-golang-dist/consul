// +build !consulent

package structs

func (dest *ServiceRouteDestination) GetEnterpriseMeta() *EnterpriseMeta {
	return DefaultEnterpriseMeta()
}

func (split *ServiceSplit) GetEnterpriseMeta() *EnterpriseMeta {
	return DefaultEnterpriseMeta()
}

func (redir *ServiceResolverRedirect) GetEnterpriseMeta() *EnterpriseMeta {
	return DefaultEnterpriseMeta()
}

func (failover *ServiceResolverFailover) GetEnterpriseMeta() *EnterpriseMeta {
	return DefaultEnterpriseMeta()
}

func (req *DiscoveryChainRequest) GetEnterpriseMeta() *EnterpriseMeta {
	return DefaultEnterpriseMeta()
}
