// +build consulent

package connect

import (
	"fmt"

	"github.com/hashicorp/consul/proto/pbpartition"
)

func (id SpiffeIDAgent) uriPath() string {
	path := fmt.Sprintf("/agent/client/dc/%s/id/%s", id.Datacenter, id.Agent)
	if ap := id.PartitionOrDefault(); ap != "" && ap != pbpartition.DefaultName {
		return "/ap/" + ap + path
	}
	return path
}
