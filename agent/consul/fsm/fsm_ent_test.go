// +build consulent

package fsm

import (
	"github.com/hashicorp/consul/agent/agentpb"
)

func writeTestEntMeta(fsm *FSM) error {
	return fsm.state.NamespaceWrite(3,
		&agentpb.Namespace{
			Name: "default",
		}, false)
}
