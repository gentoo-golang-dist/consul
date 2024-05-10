//go:build consulent

package discovery

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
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

// fetchServiceFromSamenessGroup fetches a service from a sameness group.
func (f *V1DataFetcher) fetchServiceFromSamenessGroup(ctx Context, req *QueryPayload,
	cfg *V1DataFetcherDynamicConfig, lookupType LookupType) ([]*Result, error) {
	f.logger.Trace(fmt.Sprintf("fetchServiceFromSamenessGroup - req: %+v", req))
	if req.Tenancy.SamenessGroup == "" {
		return nil, errors.New("sameness groups must be provided for service lookups")
	}

	reqEntMeta := queryTenancyToEntMeta(req.Tenancy)
	queryTenancies, err := f.fetchSamenessGroupTenancies(req.Tenancy.SamenessGroup, reqEntMeta, ctx, cfg)
	if err != nil {
		return nil, err
	}

	// Loop over the localities and return as soon as a lookup is successful
	for _, tenancy := range queryTenancies {
		// TODO: this is where the effective Datacenter comes
		requestBasedOnLocality := &QueryPayload{
			Name:           req.Name,
			PortName:       req.PortName,
			Tag:            req.Tag,
			SourceIP:       req.SourceIP,
			Tenancy:        tenancy,
			EnableFailover: req.EnableFailover,
		}
		results, err := f.fetchServiceBasedOnTenancy(ctx, requestBasedOnLocality,
			cfg, lookupType)
		if errors.Is(err, ErrNotFound) {
			// If we get no data, we continue to the next locality
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(results) > 0 {
			return results, nil
		}
	}

	// We've exhausted all DNS possibilities so return here
	return nil, ErrNotFound
}

// fetchSamenessGroupQueryLocalities returns the localities for a sameness group.
func (f *V1DataFetcher) fetchSamenessGroupTenancies(samenessGroup string, reqEntMeta acl.EnterpriseMeta, ctx Context, cfg *V1DataFetcherDynamicConfig) ([]QueryTenancy, error) {
	f.logger.Trace(fmt.Sprintf("fetchSamenessGroupQueryLocalities - samenessGroup: %+v", samenessGroup))
	// The ap is used for retrieving the sameness group and also used
	// in subsequent dns lookups
	req := &structs.ConfigEntryQuery{
		Kind: structs.SamenessGroup,
		Name: samenessGroup,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: reqEntMeta.Partition,
		},
		QueryOptions: structs.QueryOptions{
			Token:            ctx.Token,
			AllowStale:       cfg.AllowStale,
			MaxAge:           cfg.CacheMaxAge,
			UseCache:         cfg.UseCache,
			MaxStaleDuration: cfg.MaxStale,
		},
	}
	sg, _, err := f.rpcFuncForSamenessGroup(context.TODO(), req)
	if err != nil {
		return nil, err
	}

	if !sg.DefaultForFailover {
		f.logger.Error("sameness group must be default for failover to be used in DNS queries", "sameness_group", sg)
		// should return not found so that it maps to dns.RCodeNameError
		return nil, ErrNotFound
	}

	samenessTenancies := make([]QueryTenancy, 0, len(sg.Members)+1) // +1 for the potential local partition
	for _, sgm := range sg.AllMembers() {
		samenessTenancies = append(samenessTenancies, samenessGroupMemberToTenancy(sgm, reqEntMeta, cfg.Datacenter))
	}

	return samenessTenancies, nil
}

func samenessGroupMemberToTenancy(sgm structs.SamenessGroupMember, reqEntMeta acl.EnterpriseMeta, defaultDatacenter string) QueryTenancy {
	var result QueryTenancy

	if sgm.Peer != "" {
		result.Peer = sgm.Peer
	}

	// If we are looking for a partition member, add that as the ap
	// otherwise use the provided ap
	if sgm.Partition != "" {
		result.Partition = sgm.Partition
	} else if reqEntMeta.Partition != "" {
		result.Partition = reqEntMeta.Partition
	}

	if reqEntMeta.Namespace != "" {
		result.Namespace = reqEntMeta.Namespace
	}

	// Only one of dc or peer can be used.
	if result.Peer == "" {
		result.Datacenter = defaultDatacenter
	}

	return result
}
