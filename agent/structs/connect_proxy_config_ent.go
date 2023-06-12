//go:build consulent
// +build consulent

package structs

import "github.com/hashicorp/consul/acl"

func (us *Upstream) GetEnterpriseMeta() *acl.EnterpriseMeta {
	if us == nil {
		return DefaultEnterpriseMetaInDefaultPartition()
	}
	entMeta := acl.NewEnterpriseMetaWithPartition(us.DestinationPartition, us.DestinationNamespace)
	entMeta.Normalize()
	return &entMeta
}

func (us *Upstream) DestinationID() PeeredServiceName {
	entMeta := acl.NewEnterpriseMetaWithPartition(us.DestinationPartition, us.DestinationNamespace)
	return PeeredServiceName{
		Peer:        us.DestinationPeer,
		ServiceName: NewServiceName(us.DestinationName, &entMeta),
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
