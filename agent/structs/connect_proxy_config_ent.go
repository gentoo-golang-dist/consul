//go:build consulent
// +build consulent

package structs

import "github.com/hashicorp/consul/acl"

func (us *Upstream) GetEnterpriseMeta() *acl.EnterpriseMeta {
	if us == nil {
		return DefaultEnterpriseMetaInDefaultPartition()
	}
	entMeta := acl.NewEnterpriseMetaWithPartition(us.DestinationPartition, us.DestinationNamespace)
	return &entMeta
}

func (us *Upstream) DestinationID() ServiceID {
	return ServiceID{
		ID:             us.DestinationName,
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(us.DestinationPartition, us.DestinationNamespace),
	}
}

func (us *Upstream) enterpriseStringPrefix() string {
	if us.DestinationType == UpstreamDestTypePreparedQuery {
		return ""
	}

	ap := acl.PartitionOrDefault(us.DestinationPartition)
	ns := acl.NamespaceOrDefault(us.DestinationNamespace)

	if ap == acl.DefaultPartitionName && ns == acl.DefaultNamespaceName {
		return ""
	}

	return ap + "/" + ns + "/"
}
