//go:build consulent

package discovery

import (
	"github.com/hashicorp/consul/acl"
)

func (f *V1DataFetcher) NormalizeRequest(req *QueryPayload) {
	// If we do not have an explicit partition in the request, we use the agent's
	if req.Tenancy.Partition == "" {
		req.Tenancy.Partition = f.defaultEnterpriseMeta.Partition
	}
}

func validateEnterpriseTenancy(_ QueryTenancy) error {
	// all tenancy fields are valid for enterprise
	return nil
}

func queryTenancyToEntMeta(tenancy QueryTenancy) acl.EnterpriseMeta {
	return acl.EnterpriseMeta{
		Namespace: acl.NamespaceOrDefault(tenancy.Namespace),
		Partition: acl.PartitionOrDefault(tenancy.Partition),
	}
}
