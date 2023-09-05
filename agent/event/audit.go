//go:build consulent
// +build consulent

package event

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/eventlogger"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-uuid"
)

// Define constants for string types that we reference often in audit event creation and validation.
// note(kit): as this grows we'll probably want to split each type out into its own const grouping.
const (
	AuditEvent                  eventlogger.EventType = "audit"
	BestEffortDeliveryGuarantee                       = "best-effort"
	FileSink                    SinkType              = "file"
	JSONSinkFormat              SinkFormat            = "json"
	HTTPEvent                   PayloadType           = "HTTPEvent"
	RPCEvent                    PayloadType           = "RPCEvent"
	StageStart                  Stage                 = "OperationStart"
	StageComplete               Stage                 = "OperationComplete"
	VBeta                       Version               = "0"
	V1                          Version               = "1"
)

type (
	// PayloadType is used to distinguish what kind of payload is contained
	PayloadType string
	// SinkFormat is used to validate acceptable sink formatters
	SinkFormat string
	// SinkType defines the type fields that we support on auditing sinks
	SinkType string
	// Stage allows us to mark that an event is part of a series
	Stage string
	// Version defines what versions of the audit schema are supported
	Version string
)

// Here we define some collections used in validating event payloads. The slices are used to print acceptable options
// for validators, and the sets are used to check membership in validators.
var (
	payloadTypes    = []PayloadType{HTTPEvent, RPCEvent}
	payloadTypesSet = map[PayloadType]bool{HTTPEvent: true, RPCEvent: true}
	stages          = []Stage{StageStart, StageComplete}
	stageSet        = map[Stage]bool{StageStart: true, StageComplete: true}
	versions        = []Version{VBeta, V1}
	verSet          = map[Version]bool{VBeta: true, V1: true}
)

// AuditSink defines the runtime configuration we need to build pipelines (which always end in a sink) from
// on-disk or CLI config.
type AuditSink struct {
	Name              string
	Type              SinkType
	Format            SinkFormat
	Path              string
	FileName          string
	DeliveryGuarantee string
	Mode              os.FileMode
	RotateBytes       int
	RotateDuration    time.Duration
	RotateMaxFiles    int
}

// Auth provides an accessorID
type Auth struct {
	AccessorID  string                       `json:"accessor_id"`
	Description string                       `json:"description,omitempty"`
	CreateTime  *time.Time                   `json:"create_time,omitempty"`
	Global      bool                         `json:"global,omitempty"`
	Type        string                       `json:"type,omitempty"`
	Namespace   string                       `json:"namespace,omitempty"`
	AuthMethod  string                       `json:"auth_method,omitempty"`
	Error       string                       `json:"error,omitempty"`
	Policies    []structs.ACLTokenPolicyLink `json:"policies,omitempty"`
	Roles       []structs.ACLTokenRoleLink   `json:"roles,omitempty"`
}

// Request defines the operation, endpoints, and parameters a user provides when making a Consul request
type Request struct {
	Operation   string              `json:"operation"`
	Endpoint    string              `json:"endpoint"`
	ID          string              `json:"id,omitempty"`
	Namespace   string              `json:"namespace,omitempty"`
	RemoteAddr  string              `json:"remote_addr,omitempty"`
	UserAgent   string              `json:"user_agent,omitempty"`
	NodeMeta    map[string]string   `json:"node_meta,omitempty"`
	Host        string              `json:"host,omitempty"`
	RequestURI  string              `json:"request_uri,omitempty"`
	QueryParams map[string][]string `json:"query_params,omitempty"`
	Headers     map[string][]string `json:"headers,omitempty"`
	Partition   string              `json:"partition,omitempty"`
	Data        map[string]any      `json:"data,omitempty"`
}

// Response defines the result of a user request
type Response struct {
	Status string `json:"status,omitempty"`
	Raw    []byte `json:"raw,omitempty"`
	Error  string `json:"error,omitempty"`
}

// AuditPayload is the top-level object we pass into the the eventer when constructing an audit event.
// It contains all possible fields, required and optional.
type AuditPayload struct {
	ID        string      `json:"id"`
	Version   Version     `json:"version"`
	Type      PayloadType `json:"type"`
	Timestamp time.Time   `json:"timestamp"`
	Auth      *Auth       `json:"auth"`
	Request   *Request    `json:"request"`
	Response  *Response   `json:"response,omitempty"`
	Stage     Stage       `json:"stage,omitempty"`
}

// AuditConfig is used to pass values to an auditor at construction time
type AuditConfig struct {
	ctx        context.Context
	Log        hclog.Logger
	Enabled    bool
	Sinks      []AuditSink
	RPCEnabled bool
	AuditSalt  string
}

// auditor is used to provide runtime configuration for the auditor.
type auditor struct {
	ctx   context.Context
	log   hclog.Logger
	sinks []AuditSink
}

// newAuditor takes configuration and builds the state needed to generate audit pipelines
func newAuditor(cfg AuditConfig) auditor {
	// Validate auditor configuration
	if cfg.Enabled {
		if cfg.Sinks != nil && len(cfg.Sinks) <= 0 {
			cfg.Log.Error("auditor must have a sink")
		}

		//  Map sinks coming in from config set the path and fileName on each
		sinks := mapAuditSink(cfg.Sinks, func(sink AuditSink) AuditSink {
			fileName := filepath.Base(sink.Path)
			path := filepath.Dir(sink.Path)
			newSink := sink
			newSink.FileName = fileName
			newSink.Path = path
			return newSink
		})

		return auditor{
			ctx:   cfg.ctx,
			log:   cfg.Log,
			sinks: sinks,
		}
	}
	return auditor{}
}

// nodes generates a set of Nodes that we use to generate a pipeline.
func (a *auditor) nodes() []Node {
	nodes := make([]Node, 0)

	// create validator and add to nodes
	validatorNode := AuditValidator{
		log: a.log,
	}
	validatorID, err := nodeUUID()
	if err != nil {
		a.log.Error("unable to generate uuid", "error", err)
	}
	nodes = append(nodes, Node{
		id: validatorID,
		v:  &validatorNode,
	})

	// create jsonFmt and add to nodes
	jsonfmtID, err := nodeUUID()
	if err != nil {
		a.log.Error("unable to generate uuid", "error", err)
	}
	jsonfmtNode := eventlogger.JSONFormatter{}
	nodes = append(nodes, Node{
		id: jsonfmtID,
		v:  &jsonfmtNode,
	})

	// create fileSink and add to nodes
	// todo(kit): We should be able to handle multiple sinks by implementing multiple pipelines with different sinks
	var fileSinkNode eventlogger.FileSink
	if 0 < len(a.sinks) {
		s := a.sinks[0]
		fileSinkNode = eventlogger.FileSink{
			Format:                string(s.Format),
			Path:                  s.Path,
			FileName:              s.FileName,
			MaxBytes:              s.RotateBytes,
			MaxDuration:           s.RotateDuration,
			MaxFiles:              s.RotateMaxFiles,
			Mode:                  s.Mode,
			TimestampOnlyOnRotate: true,
		}
	}

	fileSinkID, err := nodeUUID()
	if err != nil {
		a.log.Error("unable to generate uuid", "error", err)
	}
	nodes = append(nodes, Node{
		id: fileSinkID,
		v:  &fileSinkNode,
	})

	return nodes
}

// newPipeline creates an event pipeline for the "audit" EventType
func (a *auditor) newPipeline(nodes []Node) eventlogger.Pipeline {

	// generate uuid for pipeline id
	uID, err := uuid.GenerateUUID()
	if err != nil {
		a.log.Error("unable to generate uuid", "error", err)
	}
	id := eventlogger.PipelineID(uID)

	// convert slice of nodes to slice of NodeIDs
	var nIDs []eventlogger.NodeID
	for _, n := range nodes {
		nIDs = append(nIDs, n.id)
	}

	return eventlogger.Pipeline{
		PipelineID: id,
		EventType:  "audit",
		NodeIDs:    nIDs,
	}
}

// nodeUUID generates a UUID and types it as a NodeID
func nodeUUID() (eventlogger.NodeID, error) {
	id, err := uuid.GenerateUUID()
	nodeID := eventlogger.NodeID(id)
	if err != nil {
		return "", err
	}
	return nodeID, nil
}

// Takes a slice of audit sinks and returns a new slice of sinks in which f is applied to all members of the collection.
func mapAuditSink(vs []AuditSink, f func(AuditSink) AuditSink) []AuditSink {
	vsm := make([]AuditSink, len(vs))
	for i, v := range vs {
		vsm[i] = f(v)
	}
	return vsm
}

// This removes sensitive data from request body before data is audited/saved.
func BuildRequestBody(data []byte, endpoint string, c AuditConfig) (map[string]any, error) {
	var body map[string]interface{}

	// do not read request/response body if endpoints is in denylist
	if isDenyListed(endpoint) {
		return nil, nil
	}

	err := json.Unmarshal(data, &body)
	if err != nil {
		return nil, err
	}
	return redactSensitiveData(body, endpoint, c)
}

// redactSensitiveData HMACs any value that has not been allow listed
// in audit_allow_list. It uses `field` and `endpoint` to determine if the data should
// be hmac'ed or raw.
//
// example 1. ALLOWLIST: if we have a an object like: { "Name": [{"SomeField": "test"}] } with endpoint:
// `/v1/acl/policy`. This will return { "Name": [{"SomeField": "test"}] } as `SomeField` is
// allowlisted. If `Name` is allowlisted and `SomeField` isn't allow listed, this will result in:
// `{ "Name": [{"SomeField": "hmac_sha256:5d89dc..."}] }`
//
// example 2. NOT ALLOWLISTED: if we have an object like: { "RandomField": [{"SomeField": "test"}] } with endpoint:
// `v1/acl/policy`. This will return something along the lines of:
// { "RandomField": [{"SomeField": "hmac_sha256:5d89dc..."}] }
// all the keys won't be HMAC'ed, just the actual values
func redactSensitiveData(data any, endpoint string, c AuditConfig) (map[string]any, error) {
	m, ok := data.(map[string]any)

	if !ok {
		return nil, fmt.Errorf("Failed to convert data for audit")
	}

	for key, value := range m {
		data, err := redactDataBasedOnKind(reflect.ValueOf(value).Kind(), value, endpoint, key, c)
		if err != nil {
			return nil, err
		}
		m[key] = data
	}
	return m, nil
}

func redactDataBasedOnKind(k reflect.Kind, v any, endpoint string, field string, c AuditConfig) (any, error) {
	var (
		data any
		err  error
	)
	switch k {
	case reflect.Map:
		data, err = redactSensitiveData(v, endpoint, c)
	case reflect.Slice:
		data, err = redactSlice(field, v, endpoint, c)
	default:
		data, err = encodeData(v, field, endpoint, c)
	}
	return data, err
}

func redactSlice(field string, val any, endpoint string, c AuditConfig) ([]any, error) {
	var es []any
	s, ok := val.([]any)
	if !ok {
		return nil, fmt.Errorf("cannot unmarshall object into type []any")
	}
	for _, v := range s {
		var data any
		var err error
		switch reflect.ValueOf(v).Kind() {
		case reflect.String, reflect.Bool, reflect.Float64, reflect.Int:
			data, err = encodeData(v, field, endpoint, c)
		default:
			data, err = redactSensitiveData(v, endpoint, c)
		}

		if err != nil {
			return nil, err
		}
		es = append(es, data)
	}
	return es, nil
}

func encodeData(val any, field string, endpoint string, c AuditConfig) (any, error) {
	//skip validation for allowlist fields
	if isUnredactedField(field, endpoint) {
		return val, nil
	}
	return hmacData(val, c)
}

func hmacData(val any, c AuditConfig) (string, error) {
	var sVal string
	switch v := val.(type) {
	case float64:
		sVal = strconv.FormatFloat(v, 'E', -1, 64)
	case int:
		sVal = strconv.Itoa(v)
	case bool:
		sVal = strconv.FormatBool(v)
	case string:
		sVal = v
	case nil:
	default:
		return fmt.Sprintf("unhandled data type: %T", v), nil
	}
	return HMACIdentifiedValue(sVal, c)
}
