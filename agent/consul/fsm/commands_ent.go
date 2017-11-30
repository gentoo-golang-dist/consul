package fsm

import (
	"fmt"
	"time"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/consul/agent/structs"
)

func init() {
	registerCommand(structs.AreaRequestType, (*FSM).applyAreaOperation)
}

func (c *FSM) applyAreaOperation(buf []byte, index uint64) interface{} {
	var req structs.AreaRequest
	if err := structs.Decode(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode request: %v", err))
	}
	defer metrics.MeasureSince([]string{"consul", "fsm", "area"}, time.Now())
	defer metrics.MeasureSince([]string{"fsm", "area"}, time.Now())
	switch req.Op {
	case structs.AreaCreate:
		return c.state.AreaSet(index, req.Area)
	case structs.AreaUpdate:
		return c.state.AreaUpdate(index, req.Area)
	case structs.AreaDelete:
		return c.state.AreaDelete(index, req.Area.ID)
	default:
		c.logger.Printf("[WARN] consul.fsm: Invalid Area operation '%s'", req.Op)
		return fmt.Errorf("Invalid Area operation '%s'", req.Op)
	}
}
