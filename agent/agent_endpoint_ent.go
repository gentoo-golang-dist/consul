//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"

	"github.com/hashicorp/consul/acl"
)

func (s *HTTPHandlers) validateRequestPartition(resp http.ResponseWriter, entMeta *acl.EnterpriseMeta) bool {
	if s.agent.config.PartitionOrDefault() == entMeta.PartitionOrDefault() {
		return true
	}

	resp.WriteHeader(http.StatusBadRequest)
	fmt.Fprintf(resp, "request targets partition %q which does not match agent partition %q\n",
		entMeta.PartitionOrDefault(), s.agent.config.PartitionOrDefault())
	return false
}
