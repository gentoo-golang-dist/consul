//go:build consulent
// +build consulent

package proxycfg

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func UpstreamIDString(typ, dc, name string, entMeta *structs.EnterpriseMeta) string {
	ret := fmt.Sprintf("%s/%s/%s", entMeta.PartitionOrDefault(), entMeta.NamespaceOrDefault(), name)

	if dc != "" {
		ret += "?dc=" + dc
	}

	if typ == "" || typ == structs.UpstreamDestTypeService {
		return ret
	}

	return typ + ":" + ret
}

func parseInnerUpstreamIDString(input string) (string, *structs.EnterpriseMeta) {
	parts := strings.SplitN(input, "/", 3)

	if len(parts) == 1 { // OSS
		return input, structs.DefaultEnterpriseMetaInDefaultPartition()
	}

	entMeta := structs.NewEnterpriseMetaWithPartition(parts[0], parts[1])
	entMeta.Normalize()
	return parts[2], &entMeta
}

func (u UpstreamID) enterpriseIdentifierPrefix() string {
	switch {
	case u.Type == structs.UpstreamDestTypePreparedQuery:
		return ""
	case u.Namespace != "" && u.Namespace != acl.DefaultNamespaceName:
		fallthrough
	case u.Partition != "" && u.Partition != acl.DefaultPartitionName:
		return structs.PartitionOrDefault(u.Partition) + "/" + structs.NamespaceOrDefault(u.Namespace) + "/"
	default:
		return ""
	}
}
