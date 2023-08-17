//go:build consulent
// +build consulent

package proxystateconverter

import (
	"fmt"

	"github.com/hashicorp/consul/envoyextensions/xdscommon"
)

func (ft discoChainTargets) orderByLocality() ([]discoChainTargetGroup, error) {
	regions := make(map[string]int, len(ft.failoverPolicy.Regions))
	for i, r := range ft.failoverPolicy.Regions {
		regions[r] = i
	}

	var localDC []targetInfo
	regionBuckets := make([][]targetInfo, len(ft.failoverPolicy.Regions))
	var everythingElse []targetInfo
	// This preserves the order of failover targets for targets at the
	// same match level.
	for _, t := range ft.targets {
		if t.Region == nil {
			localDC = append(localDC, t)
			continue
		}

		if i, ok := regions[*t.Region]; ok {
			regionBuckets[i] = append(regionBuckets[i], t)
			continue
		}

		everythingElse = append(everythingElse, t)
	}

	var ordered []targetInfo
	ordered = append(ordered, localDC...)
	for _, targets := range regionBuckets {
		ordered = append(ordered, targets...)
	}
	ordered = append(ordered, everythingElse...)

	var targetGroups []discoChainTargetGroup
	for i, t := range ordered {
		targetGroups = append(targetGroups, discoChainTargetGroup{
			ClusterName: fmt.Sprintf("%s%d~%s", xdscommon.FailoverClusterNamePrefix, i, ft.baseClusterName),
			Targets:     []targetInfo{t},
		})
	}

	return targetGroups, nil
}
