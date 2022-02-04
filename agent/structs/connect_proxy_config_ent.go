//go:build consulent
// +build consulent

package structs

import "github.com/hashicorp/consul/acl"

func (us *Upstream) GetEnterpriseMeta() *EnterpriseMeta {
	if us == nil {
		return DefaultEnterpriseMetaInDefaultPartition()
	}
	entMeta := NewEnterpriseMetaWithPartition(us.DestinationPartition, us.DestinationNamespace)
	return &entMeta
}

func (us *Upstream) DestinationID() ServiceID {
	return ServiceID{
		ID:             us.DestinationName,
		EnterpriseMeta: NewEnterpriseMetaWithPartition(us.DestinationPartition, us.DestinationNamespace),
	}
}

func (us *Upstream) enterpriseStringPrefix() string {
	if us.DestinationType == UpstreamDestTypePreparedQuery {
		return ""
	}

	ap := PartitionOrDefault(us.DestinationPartition)
	ns := NamespaceOrDefault(us.DestinationNamespace)

	if ap == acl.DefaultPartitionName && ns == acl.DefaultNamespaceName {
		return ""
	}

	return ap + "/" + ns + "/"
}
