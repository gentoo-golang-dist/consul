//go:build consulent
// +build consulent

package event

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/go-multierror"

	"github.com/armon/go-metrics"
	"github.com/hashicorp/eventlogger"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-uuid"
)

type AuditValidator struct {
	// Allows us to report on validation failures
	log hclog.Logger
}

// Gives us a helpful compile-time error if we don't match the eventlogger.Node interface
var _ eventlogger.Node = &AuditValidator{}

// Process rejects the events that do not conform to their payload's spec. Failing required field validation does
// does not return the event so we ensure it doesn't get written to the sink. Success and optional validators handle the
// error in place and pass the event through as normal.
func (n *AuditValidator) Process(ctx context.Context, e *eventlogger.Event) (*eventlogger.Event, error) {
	p := e.Payload.(AuditPayload)
	emptyTime := time.Time{}

	var result error
	var reject bool

	// Check payload fields
	if p.ID == "" {
		err := fmt.Errorf("payload.id must not by empty, id=%v", p.ID)
		result = multierror.Append(result, err)
		n.recordFailure(true, e, err)
		reject = true
	}
	if !verSet[p.Version] {
		err := fmt.Errorf("payload.version must be one of: %+v, version=%v", versions, p.Version)
		result = multierror.Append(result, err)
		n.recordFailure(true, e, err)
		reject = true
	}
	if !payloadTypesSet[p.Type] {
		err := fmt.Errorf("payload.type - must be one of: %+v, type=%v", payloadTypes, p.Type)
		result = multierror.Append(result, err)
		n.recordFailure(true, e, err)
		reject = true
	}
	if p.Timestamp == emptyTime {
		err := fmt.Errorf("payload.timestamp must not be the zero value, timestamp=%v", p.Timestamp)
		result = multierror.Append(result, err)
		n.recordFailure(true, e, err)
		reject = true
	}
	stage := Stage(p.Stage)
	if stage != "" && !stageSet[stage] {
		err := fmt.Errorf("payload.status must be one of: %+v, status=%v", stages, p.Stage)
		result = multierror.Append(result, err)
		n.recordFailure(false, e, err)
	}

	// TODO: RONALD - include this information or skip validation for RPCEvents
	if p.Type == HTTPEvent {
		// Validate Auth object
		if p.Auth == nil {
			err := fmt.Errorf("payload.auth must not be nil, auth=%v", p.Auth)
			result = multierror.Append(result, err)
			n.recordFailure(true, e, err)
			reject = true
		}

		accessorID := p.Auth.AccessorID
		if accessorID != "" && !isValidUUID(accessorID) {
			err := fmt.Errorf("payload.auth.accessor_id must be a valid uuid or empty, accessorID=%v", accessorID)
			result = multierror.Append(result, err)
			n.recordFailure(true, e, err)
			reject = true
		}

		// No semantic validation for p.Auth.Error
		// No semantic validation for p.Auth.Description
		// No semantic validation for p.Auth.CreateTime
		// No semantic validation for p.Auth.Global
		// No semantic validation for p.Auth.Type
		// No semantic validation for p.Auth.Roles
		// No semantic validation for p.Auth.Policies

		// Validate Request object
		if p.Request == nil {
			err := fmt.Errorf("payload.request must not be nil, request=%v", p.Request)
			result = multierror.Append(result, err)
			n.recordFailure(true, e, err)
			reject = true
		}

		op := p.Request.Operation
		if op == "" {
			err := fmt.Errorf("payload.request.operation must be filled, operation=%v", op)
			result = multierror.Append(result, err)
			n.recordFailure(true, e, err)
			reject = true
		}

		endpoint := p.Request.Endpoint
		if endpoint == "" {
			err := fmt.Errorf("payload.request.endpoint must be filled, endpoint=%v", endpoint)
			result = multierror.Append(result, err)
			n.recordFailure(true, e, err)
			reject = true
		}
	}

	// note(kit): RequestIDs will be implemented in some fashion during RPC auditing
	// No semantic validation for p.Request.ID
	// No semantic validation for p.Request.Namespace
	// No semantic validation for p.Request.RemoteAddr
	// No semantic validation for p.Request.UserAgent
	// note(kit): Can we assert that a host must be an ipaddress? What if it's a hostname?
	// No semantic validation for p.Request.Host
	// No semantic validation for p.Request.RequestURI

	// Validate Response object
	// note(kit): we could validate statuses by building a set from http.Status*.
	// No semantic validation for p.Response.Status
	// No semantic validation for p.Response.Raw
	// No semantic validation for p.Response.Error

	if reject {
		// A required field did not pass validation
		return nil, result
	} else {
		// Payload checked and passed!
		return e, result
	}
}

func (n *AuditValidator) Reopen() error {
	return nil
}
func (n *AuditValidator) Type() eventlogger.NodeType {
	return eventlogger.NodeTypeFilter
}

func (n *AuditValidator) Name() string {
	return "AuditValidator"
}

func isValidUUID(u string) bool {
	_, err := uuid.ParseUUID(u)
	return err == nil
}

// recordFailure increments metrics counter of failed events,
func (n *AuditValidator) recordFailure(required bool, e *eventlogger.Event, err error) {
	if required {
		// Required events that fail validation should be loudly written to the error log
		n.log.Error("Audit event required field failed validation", "error", err, "event", e)
		metrics.IncrCounterWithLabels(
			[]string{"audit", "event", "failed_validation"},
			1.0,
			[]metrics.Label{
				{
					Name:  "strictness",
					Value: "required",
				},
			})
	} else {
		n.log.Debug("Audit event optional field failed validation", "error", err, "event", e)
		metrics.IncrCounterWithLabels(
			[]string{"audit", "event", "failed_validation"},
			1.0,
			[]metrics.Label{
				{
					Name:  "strictness",
					Value: "optional",
				},
			})
	}
}
