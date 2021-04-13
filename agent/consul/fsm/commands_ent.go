// +build consulent

package fsm

import (
	"fmt"
	"time"

	"github.com/armon/go-metrics"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
)

func init() {
	registerCommand(structs.AreaRequestType, (*FSM).applyAreaOperation)
	registerCommand(structs.LicenseRequestType, (*FSM).applyLicense)
	registerCommand(structs.LicenseDeleteRequestType, (*FSM).applyLicenseDelete)
	registerCommand(structs.NamespaceWriteRequestType, (*FSM).applyNamespaceWrite)
	registerCommand(structs.NamespaceDeleteRequestType, (*FSM).applyNamespaceDelete)
	registerCommand(structs.NamespaceDeletionStatusRequestType, (*FSM).applyNamespaceDeletionStatusUpdate)
	registerCommand(structs.PartitionWriteRequestType, (*FSM).applyPartitionWrite)
	registerCommand(structs.PartitionDeleteRequestType, (*FSM).applyPartitionDelete)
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

func (c *FSM) applyLicense(buf []byte, index uint64) interface{} {
	var req structs.LicenseSetRequest
	if err := structs.Decode(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode request: %v", err))
	}

	defer metrics.MeasureSince([]string{"fsm", "license"}, time.Now())

	if req.CAS {
		act, err := c.state.LicenseCAS(index, req.License.ModifyIndex, req.License)
		if err != nil {
			return err
		}
		return act
	}
	return c.state.LicenseSet(index, req.License)
}

func (c *FSM) applyLicenseDelete(buf []byte, index uint64) interface{} {
	var req structs.LicenseDeleteRequest
	if err := structs.Decode(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode request: %v", err))
	}

	defer metrics.MeasureSince([]string{"fsm", "license", "delete"}, time.Now())

	deleted, err := c.state.LicenseDelete(req.ModifyIndex)
	if err != nil {
		return err
	}
	return deleted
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
	var req pbnamespace.NamespaceRaftDeleteRequest
	if err := structs.DecodeProto(buf, &req); err != nil {
		panic(fmt.Errorf("failed to decode namespace delete request: %v", err))
	}

	defer metrics.MeasureSinceWithLabels([]string{"fsm", "namespace"}, time.Now(),
		[]metrics.Label{{Name: "op", Value: "delete"}})

	return c.state.NamespaceBatchDelete(index, req)
}

func (c *FSM) applyNamespaceDeletionStatusUpdate(buf []byte, index uint64) interface{} {
	var req pbnamespace.NamespaceRaftDeletionStatusUpdate
	if err := structs.DecodeProto(buf, &req); err != nil {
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

	return c.state.PartitionWrite(index, &req.Partition)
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
