//go:build consulent
// +build consulent

package xds

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-hclog"
)

func prioritizeByLocalityFailover(logger hclog.Logger, locality *structs.Locality, csns structs.CheckServiceNodes) []structs.CheckServiceNodes {
	if locality == nil {
		logger.Warn("no local service locality provided, skipping locality failover policy")
		return []structs.CheckServiceNodes{csns}
	}

	var noMatch structs.CheckServiceNodes
	var regionMatch structs.CheckServiceNodes
	var fullMatch structs.CheckServiceNodes

	for _, csn := range csns {
		l := csn.Locality()

		switch {
		case l == nil:
			noMatch = append(noMatch, csn)
		case *l == *locality:
			fullMatch = append(fullMatch, csn)
		case l.Region == locality.Region:
			regionMatch = append(regionMatch, csn)
		default:
			noMatch = append(noMatch, csn)
		}
	}

	var out []structs.CheckServiceNodes
	if len(fullMatch) > 0 {
		out = append(out, fullMatch)
	}
	if len(regionMatch) > 0 {
		out = append(out, regionMatch)
	}
	if len(noMatch) > 0 {
		out = append(out, noMatch)
	}

	return out
}
