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

// defaultMetaPartitionToAgent sets the entMeta's partition to the agent partition
// This is used the request token is generated from another partition, e.g.,
// the default initial management token. In this case, the request is still sent
// against the agent, which may in a different partition. Therefore, we default
// the partition to agent partition for improved UX.
func (s *HTTPHandlers) defaultMetaPartitionToAgent(entMeta *acl.EnterpriseMeta) {
	if entMeta.PartitionOrEmpty() == "" {
		entMeta.Partition = s.agent.config.PartitionOrDefault()
	}
}
