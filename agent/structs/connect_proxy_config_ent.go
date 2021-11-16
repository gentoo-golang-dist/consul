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

// Identifier returns a string representation that uniquely identifies the
// upstream in a canonical but human readable way.
func (us *Upstream) Identifier() string {
	name := ""
	typ := us.DestinationType

	partition := us.DestinationPartition
	// todo(partitions): remove this when all tests are fixed with default partition
	if us.DestinationPartition == "" {
		partition = acl.DefaultPartitionName
	}

	if typ != UpstreamDestTypePreparedQuery && (us.DestinationNamespace != "" || partition != acl.DefaultPartitionName) {
		name = partition + "/" + us.DestinationNamespace + "/"
	}

	name += us.DestinationName

	if us.Datacenter != "" {
		name += "?dc=" + us.Datacenter
	}

	// Service is default type so never prefix it. This is more readable and long
	// term it is the only type that matters so we can drop the prefix and have
	// nicer naming in metrics etc.
	if typ == "" || typ == UpstreamDestTypeService {
		return name
	}
	return typ + ":" + name
}
