//go:build consulent
// +build consulent

// todo(kit): should we rename this so it doesn't clash with the serf event system?
// Package event provides an eventer that can be used for eventlogging. One of the event types it handles is
// "audit".
package event

import (
	"context"
	"fmt"
	"time"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/eventlogger"
	"github.com/hashicorp/go-hclog"
)

// Config is used to provide configuration values to Eventers
type Config struct {
	Log         hclog.InterceptLogger
	AuditConfig AuditConfig
}

// Eventer contains an event broker and local configuration and state for the event pipelines
type Eventer struct {
	AuditConfig AuditConfig
	Log         hclog.InterceptLogger
	ctx         context.Context
	broker      *eventlogger.Broker
}

// NewEventer takes configuration and creates an Eventer.
func NewEventer(cfg Config) (*Eventer, error) {
	var e Eventer

	// Allocate our Eventer
	e = Eventer{
		AuditConfig: cfg.AuditConfig,
		ctx:         context.Background(),
		Log:         cfg.Log,
	}

	auditor := newAuditor(cfg.AuditConfig)

	// Create event broker
	brokerPtr, err := eventlogger.NewBroker()

	if err != nil {
		e.Log.Error("unable to create new broker", err)
		return nil, err
	}

	var broker eventlogger.Broker
	if brokerPtr != nil {
		broker = *brokerPtr
	} else {
		e.Log.Error("broker pointer is nil")
	}

	// Create audit nodes and register with broker
	auditNodes := auditor.nodes()
	for _, n := range auditNodes {
		node := n.v.(eventlogger.Node)
		err1 := broker.RegisterNode(n.id, node)
		if err1 != nil {
			e.Log.Error("unable to register node", "error", err1, "node.id", n.id, "node.v", n.v)
			break
		}
	}

	// Associate all nodes together into audit pipeline, and register with broker
	auditPipeline := auditor.newPipeline(auditNodes)
	err = broker.RegisterPipeline(auditPipeline)
	if err != nil {
		e.Log.Error("failed to register audit pipeline",
			"error", err,
			"auditPipeline.EventType", auditPipeline.EventType,
			"auditPipeline.PipelineID", auditPipeline.PipelineID,
			"auditPipeline.NodeIDs", auditPipeline.NodeIDs)
	}
	e.broker = &broker
	return &e, nil
}

// Node is a tuple of eventlogger.NodeID and eventlogger.Node. This is useful because we need to register NodeIDs with a
// broker before we can register the nodes in a pipeline on that broker. This tuple lets us build up a slice of Nodes
// and their IDs so we can register them in batches.
type Node struct {
	id eventlogger.NodeID
	v  interface{} // *eventlogger.Node
}

// Write takes an eventtype and a payload and sends it to the appropriate pipeline on its broker.
// It also handles cases for whether an eventtype is enabled, whether it's asynchronous, and offers some
// instrumentation.
func (e *Eventer) Write(et eventlogger.EventType, payload interface{}) error {
	// Instrument how long it takes for us to write an event out
	defer metrics.MeasureSince([]string{"agent", "write_event"}, time.Now())

	var err error
	switch et {
	case AuditEvent:
		if e.AuditConfig.Enabled {
			// If any sink on the auditor is set to best effort, dispatch asynchronously
			var async bool
			for _, sink := range e.AuditConfig.Sinks {
				if sink.DeliveryGuarantee == "best-effort" {
					async = true
				}
			}

			p, ok := payload.(AuditPayload)

			if !ok {
				return fmt.Errorf("Unexpected payload type for audit events.")
			}

			if p.Type == RPCEvent && !e.AuditConfig.RPCEnabled {
				//skipping rpc logs when not enabled
				return nil
			}

			if async {
				go e.broker.Send(e.ctx, et, payload)
				metrics.IncrCounter([]string{"agent", "event"}, 1.0)
				return nil
			}

			// note(kit): performing guaranteed delivery of audit events would involve checking the count of the
			// 	status.Warnings field, which is a slice of errors coming back from the first return value of .Send()
			_, err = e.broker.Send(e.ctx, et, payload)
			metrics.IncrCounter([]string{"agent", "event"}, 1.0)
			return err
		}
	default:
		_, err = e.broker.Send(e.ctx, et, payload)
		metrics.IncrCounter([]string{"agent", "event"}, 1.0)
		return err
	}
	return nil
}
