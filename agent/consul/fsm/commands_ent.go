//go:build consulent

package fsm

import (
	"fmt"
	"time"

	"github.com/armon/go-metrics"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func init() {
	registerCommand(structs.AreaRequestType, (*FSM).applyAreaOperation)
	registerCommand(structs.NamespaceWriteRequestType, (*FSM).applyNamespaceWrite)
	registerCommand(structs.NamespaceDeleteRequestType, (*FSM).applyNamespaceDelete)
	registerCommand(structs.NamespaceDeletionStatusRequestType, (*FSM).applyNamespaceDeletionStatusUpdate)
	registerCommand(structs.PartitionWriteRequestType, (*FSM).applyPartitionWrite)
	registerCommand(structs.PartitionDeleteRequestType, (*FSM).applyPartitionDelete)

	// These two are here to allow upgrades to work but essentially this will prevent
	// Consul 1.10+ nodes from dealing with licenses in Raft
	registerCommand(structs.LicenseRequestType, (*FSM).Noop)
	registerCommand(structs.LicenseDeleteRequestType, (*FSM).Noop)
	registerCommand(structs.CensusRequestType, (*FSM).applyCensus)
}

func (c *FSM) Noop(_ []byte, _ uint64) interface{} {
	// this is explicitly not returning an error. If a node utilizing
	// this noop version will have received the request it either is in
	// the raft.db or is being sent from the leader which is not on the
	// same version yet. In both situations there is no user request for
	// which to setup the response and notify the user. In both of these
	// the error would not go anywhere so why send it back.
	return nil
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
		c.logger.Warn("Invalid Area operation", "operation", req.Op)
		return fmt.Errorf("Invalid Area operation '%s'", req.Op)
	}
}

func (c *FSM) applyNamespaceWrite(buf []byte, index uint64) interface{} {
	var req pbnamespace.NamespaceRaftWriteRequest
	if err := structs.DecodeProto(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode namespace write request: %v", err))
	}

	defer metrics.MeasureSinceWithLabels([]string{"fsm", "namespace"}, time.Now(),
		[]metrics.Label{{Name: "op", Value: "write"}})

	return c.state.NamespaceBatchWrite(index, req.Namespaces, req.AllowMissingACLIDs)
}

func (c *FSM) applyNamespaceDelete(buf []byte, index uint64) interface{} {
	req := &pbnamespace.NamespaceRaftDeleteRequest{}
	if err := structs.DecodeProto(buf, req); err != nil {
		panic(fmt.Errorf("failed to decode namespace delete request: %v", err))
	}

	defer metrics.MeasureSinceWithLabels([]string{"fsm", "namespace"}, time.Now(),
		[]metrics.Label{{Name: "op", Value: "delete"}})

	return c.state.NamespaceBatchDelete(index, req)
}

func (c *FSM) applyNamespaceDeletionStatusUpdate(buf []byte, index uint64) interface{} {
	req := &pbnamespace.NamespaceRaftDeletionStatusUpdate{}
	if err := structs.DecodeProto(buf, req); err != nil {
		panic(fmt.Errorf("failed to decode namespace delete request: %v", err))
	}

	defer metrics.MeasureSinceWithLabels([]string{"fsm", "namespace"}, time.Now(),
		[]metrics.Label{{Name: "op", Value: "deletion-status-update"}})

	return c.state.NamespaceDeletionStatusUpdate(index, req)
}

func (c *FSM) applyPartitionWrite(buf []byte, index uint64) interface{} {
	var req pbpartition.PartitionWriteRequest
	if err := structs.DecodeProto(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode partition write request: %v", err))
	}

	defer metrics.MeasureSinceWithLabels([]string{"fsm", "partition"}, time.Now(),
		[]metrics.Label{{Name: "op", Value: "write"}})

	return c.state.PartitionWrite(index, req.Partition)
}

func (c *FSM) applyPartitionDelete(buf []byte, index uint64) interface{} {
	var req pbpartition.PartitionDeleteRequest
	if err := structs.DecodeProto(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode partition delete request: %v", err))
	}

	defer metrics.MeasureSinceWithLabels([]string{"fsm", "partition"}, time.Now(),
		[]metrics.Label{{Name: "op", Value: "delete"}})

	return c.state.PartitionDelete(index, req.Name)
}

func (f *FSM) applyCensus(buf []byte, index uint64) interface{} {
	var req structs.CensusRequest
	if err := decodeCensusUtilizationRequest(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode census utilization request: %v", err))
	}
	switch req.Action {
	case api.CensusPut:
		return f.state.CensusPut(index, &req)

	case api.CensusPrune:
		_, err := f.state.CensusPrune(index, req.Cutoff.UTC())
		return err

	default:
		return fmt.Errorf("unknown census action: %s", req.Action)
	}
}
