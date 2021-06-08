// +build consulent

package connect

import (
	"fmt"
)

func (id SpiffeIDAgent) uriPath() string {
	path := fmt.Sprintf("/agent/client/dc/%s/id/%s", id.Datacenter, id.Agent)
	// TODO(rb)(partitions): after the default partition name in ENT stops being emptystring, this conditional can go away
	if ap := id.PartitionOrDefault(); ap != "" {
		return "/ap/" + ap + path
	}
	return path
}
