//go:build consulent

package discovery

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

// fetchServiceFromSamenessGroup fetches a service from a sameness group.
func (f *V1DataFetcher) fetchServiceFromSamenessGroup(ctx Context, req *QueryPayload) ([]*Result, error) {
	f.logger.Debug(fmt.Sprintf("fetchServiceFromSamenessGroup - req: %+v", req))
	if req.Tenancy.SamenessGroup == nil {
		return nil, errors.New("sameness groups must be provided for service lookups")
	}

	queryLocalities, err := f.fetchSamenessGroupQueryLocalities(req.Tenancy.SamenessGroup, ctx)
	if err != nil {
		return nil, err
	}

	cfg := f.dynamicConfig.Load().(*v1DataFetcherDynamicConfig)
	// Loop over the localities and return as soon as a lookup is successful
	for _, locality := range queryLocalities {
		tenancy, err := GetQueryTenancyBasedOnLocality(locality, cfg.datacenter)
		if err != nil {
			return nil, err
		}
		requestBasedOnLocality := &QueryPayload{
			Name:            req.Name,
			PortName:        req.PortName,
			Tag:             req.Tag,
			RemoteAddr:      req.RemoteAddr,
			Tenancy:         tenancy,
			DisableFailover: req.DisableFailover,
		}
		results, err := f.fetchServiceBasedOnTenancy(ctx, requestBasedOnLocality)
		if err != nil {
			return nil, err
		}
		if len(results) > 0 {
			return results, nil
		}
	}

	// We've exhausted all DNS possibilities so return here
	return nil, err
}

// fetchSamenessGroupQueryLocalities returns the localities for a sameness group.
func (f *V1DataFetcher) fetchSamenessGroupQueryLocalities(samenessGroup *SamenessGroup, ctx Context) ([]QueryLocality, error) {
	f.logger.Debug(fmt.Sprintf("fetchSamenessGroupQueryLocalities - samenessGroup: %+v", samenessGroup))
	cfg := f.dynamicConfig.Load().(*v1DataFetcherDynamicConfig)
	// The ap is used for retrieving the sameness group and also used
	// in subsequent dns lookups
	req := &structs.ConfigEntryQuery{
		Kind: structs.SamenessGroup,
		Name: samenessGroup.Name,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: samenessGroup.EnterpriseMeta.Partition,
		},
		QueryOptions: structs.QueryOptions{
			Token:            ctx.Token,
			AllowStale:       cfg.allowStale,
			MaxAge:           cfg.cacheMaxAge,
			UseCache:         cfg.useCache,
			MaxStaleDuration: cfg.maxStale,
		},
	}
	sg, _, err := f.rpcFuncForSamenessGroup(context.TODO(), req)
	if err != nil {
		return nil, err
	}
	labelGroups := make([][]string, 0)
	for _, sgm := range sg.AllMembers() {
		labelGroups = append(labelGroups, samenessGroupMemberToLocality(sgm, samenessGroup.EnterpriseMeta.Namespace, samenessGroup.EnterpriseMeta.Partition))
	}

	//Loop through the groups of labels and parse the respective localities
	localities := make([]QueryLocality, 0)
	for _, sqs := range labelGroups {
		locality, ok := ParseLocality(sqs, cfg.defaultEntMeta, cfg.enterpriseDNSConfig)
		if !ok {
			return nil, errors.New("invalid locality")
		}
		localities = append(localities, locality)
	}

	return localities, nil
}
