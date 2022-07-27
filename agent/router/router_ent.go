//go:build consulent
// +build consulent

package router

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
)

// UpdateArea updates the settings of the given AreaID
func (r *Router) UpdateArea(areaID types.AreaID, area *structs.Area) error {
	r.Lock()
	defer r.Unlock()

	// Update the TLS setting in the area info and manager
	info, ok := r.areas[areaID]
	if !ok {
		return fmt.Errorf("area ID %q does not exist", areaID)
	}

	info.useTLS = area.UseTLS
	for _, m := range info.managers {
		m.manager.UpdateTLS(area.UseTLS)
	}
	return nil
}
