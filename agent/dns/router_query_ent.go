//go:build consulent

package dns

import (
	"errors"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/discovery"
)

// getQueryTenancyForService returns a discovery.QueryTenancy for a service query from a DNS message.
func getQueryTenancyForService(querySuffixes []string,
	defaultEntMeta acl.EnterpriseMeta, cfg *RouterDynamicConfig, defaultDatacenter string) (discovery.QueryTenancy, error) {
	qs, ok := discovery.ParseSameness(querySuffixes, defaultEntMeta)
	if !ok {
		return discovery.QueryTenancy{}, errors.New("DNS name not found")
	}
	// If there is no sameness group then get tenancy from labels / locality.
	// Sameness should not be filled in.
	if qs.SamenessGroup == "" {
		locality, ok := discovery.ParseLocality(querySuffixes, defaultEntMeta, cfg.EnterpriseDNSConfig)
		if !ok {
			return discovery.QueryTenancy{}, errors.New("invalid locality")
		}
		return discovery.GetQueryTenancyBasedOnLocality(locality, defaultDatacenter)
	}

	// If there is a sameness group then set the sameness on the tenancy.
	// The discovery query processor will need to use this information to
	// get multiple localities from the sameness group and then query each
	// and returning with the first response.  The tenancy will be set with
	// each locality.
	return discovery.QueryTenancy{
		SamenessGroup: &discovery.SamenessGroup{
			Name: qs.SamenessGroup,
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: qs.Partition,
			},
		},
	}, nil
}
