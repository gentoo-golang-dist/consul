// +build consulent

package structs

import "github.com/hashicorp/consul/acl"

func (us *Upstream) GetEnterpriseMeta() *EnterpriseMeta {
	if us == nil {
		return DefaultEnterpriseMetaInDefaultPartition()
	}
	return &EnterpriseMeta{Namespace: us.DestinationNamespace}
}

func (us *Upstream) DestinationID() ServiceID {
	return ServiceID{
		ID: us.DestinationName,
		// todo(partitions): use real partition from upstream
		EnterpriseMeta: EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: us.DestinationNamespace},
	}
}

// Identifier returns a string representation that uniquely identifies the
// upstream in a canonical but human readable way.
func (us *Upstream) Identifier() string {
	name := us.DestinationName
	typ := us.DestinationType
	// todo(partitions): use DestinationPartition from upstream
	partition := us.GetEnterpriseMeta().PartitionOrDefault()

	if typ != UpstreamDestTypePreparedQuery && (us.DestinationNamespace != "" || partition != acl.DefaultPartitionName) {
		name = partition + "/" + us.DestinationNamespace + "/" + us.DestinationName
	}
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
