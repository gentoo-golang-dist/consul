// +build consulent

package agent

import (
	"fmt"
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
)

func (s *HTTPHandlers) validateRequestPartition(resp http.ResponseWriter, entMeta *structs.EnterpriseMeta) bool {
	if s.agent.config.PartitionOrDefault() == entMeta.PartitionOrDefault() {
		return true
	}

	resp.WriteHeader(http.StatusBadRequest)
	fmt.Fprintf(resp, "partition %q does not match current partition %q\n",
		entMeta.PartitionOrDefault(), s.agent.config.PartitionOrDefault())
	return false
}
