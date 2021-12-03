//go:build consulent
// +build consulent

package agent

import (
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
)

func serfMemberFillAuthzContext(m *serf.Member, ctx *acl.AuthorizerContext) {
	ctx.Partition = structs.PartitionOrDefault(m.Tags["ap"])
	ctx.Namespace = ""
}

func agentServiceFillAuthzContext(s *api.AgentService, ctx *acl.AuthorizerContext) {
	ctx.Partition = structs.PartitionOrDefault(s.Partition)
	ctx.Namespace = structs.NamespaceOrDefault(s.Namespace)
}
