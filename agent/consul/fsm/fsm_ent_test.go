//go:build consulent
// +build consulent

package fsm

import (
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func writeTestEntMeta(fsm *FSM) error {
	return fsm.state.NamespaceWrite(3,
		&pbnamespace.Namespace{
			Name: "default",
		}, false)
}
