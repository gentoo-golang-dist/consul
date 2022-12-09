//go:build consulent
// +build consulent

package resolve

import (
	"fmt"

	"github.com/hashicorp/consul/api"
)

func AreaID(operator *api.Operator, areaID string, peerDatacenter string) (string, error) {
	id, dc := areaID, peerDatacenter
	if id != "" && dc != "" {
		return "", fmt.Errorf("cannot specify both -id and -peer-datacenter")
	}
	if id == "" && dc == "" {
		return "", fmt.Errorf("must specify either -id or -peer-datacenter")
	}

	if id != "" {
		return id, nil
	}

	areas, _, err := operator.AreaList(nil)
	if err != nil {
		return "", fmt.Errorf("could not look up area for peer datacenter %q: %v", dc, err)
	}

	for _, area := range areas {
		if area.PeerDatacenter == dc {
			return area.ID, nil
		}
	}

	return "", fmt.Errorf("could not find area for peer datacenter %q", dc)
}
