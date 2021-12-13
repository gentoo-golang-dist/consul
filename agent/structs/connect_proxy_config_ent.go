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

func (us *Upstream) enterpriseIdentifierPrefix() string {
	switch {
	case us.DestinationType == UpstreamDestTypePreparedQuery:
		return ""

	case us.DestinationNamespace != "":
		return PartitionOrDefault(us.DestinationPartition) + "/" + us.DestinationNamespace + "/"

	case us.DestinationPartition == acl.DefaultPartitionName:
		return ""

	case us.DestinationPartition != "":
		return us.DestinationPartition + "/" + NamespaceOrDefault(us.DestinationNamespace) + "/"

	default:
		return ""
	}
}
