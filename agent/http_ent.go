//go:build consulent

package agent

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-uuid"

	"github.com/hashicorp/consul-licensing/license"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

var (
	headersToExtract = []string{
		"Forwarded",
		"Via",
		"X-Forwarded-For",
		"X-Forwarded-Host",
		"X-Forwarded-Proto",
	}
	// Compile-check that we meet the interface for ResponseWriter
	_ http.ResponseWriter = &CompositeResponseWriter{}
	_ http.ResponseWriter = &EnterpriseResponseWriter{}
)

// CompositeResponseWriter is composed of the list of ResponseWriter so that the http handler and fork the write on multiple writer.
// In this case the writes are forken to the two writers
// 1. Zip writer, which zip encodes the payload and writes it to the http response.
// 2. Simple audit writer, which writes the payload to the audit log as string.
type CompositeResponseWriter struct {
	responseWriters []http.ResponseWriter
}

// AddResponseWriter adds a new response writer to the list of writers
func (s *CompositeResponseWriter) AddResponseWriter(w http.ResponseWriter) {
	s.responseWriters = append(s.responseWriters, w)
}

// WriteHeader writes the header to all the writers in the list
func (s *CompositeResponseWriter) WriteHeader(code int) {
	for _, w := range s.responseWriters {
		w.WriteHeader(code)
	}
}

// Flush flushes the response to all the writers in the list
func (s *CompositeResponseWriter) Flush() {
	for _, w := range s.responseWriters {
		flusher, ok := w.(http.Flusher)
		if !ok {
			continue
		}
		flusher.Flush()
	}
}

// Write writes the payload to all the writers in the list
func (s *CompositeResponseWriter) Write(b []byte) (int, error) {
	for _, w := range s.responseWriters {
		code, err := w.Write(b)
		if err != nil {
			return code, err
		}
	}
	return len(b), nil
}

// This will write only to the first writer in the list
func (s *CompositeResponseWriter) Header() http.Header {
	return s.responseWriters[0].Header()
}

// A writer which facilaitates the byte aggregation of the response.
type EnterpriseResponseWriter struct {
	header       map[string][]string
	httpCode     int
	writeHandler func(b []byte, statusCode int)
	// this is to avoid multiple writes to the audit log in cases of stream
	hasWritten200 bool
}

// Flush is a no-op for this writer
func (e *EnterpriseResponseWriter) Flush() {
	//no-op
}

// WriteHeader writes the header to the writer
func (e *EnterpriseResponseWriter) WriteHeader(statusCode int) {
	if e.httpCode == 0 {
		e.httpCode = statusCode
	}
}

// Write writes the payload to the writer
func (e *EnterpriseResponseWriter) Write(b []byte) (int, error) {
	if e.httpCode == 0 {
		e.httpCode = 200
	}
	if e.httpCode == 200 {
		if e.hasWritten200 {
			return 0, nil
		}
		e.hasWritten200 = true
	}
	e.writeHandler(b, e.httpCode)
	return 0, nil
}

// SetWriteListener sets the write handler for the writer
func (e *EnterpriseResponseWriter) SetWriteListener(handlerFunc func(b []byte, statusCode int)) {
	e.writeHandler = handlerFunc
}

// Header returns the header of the writer
func (e *EnterpriseResponseWriter) Header() http.Header {
	return e.header
}

// Forks the write request to the audit writer and the zip writer if auditing is enabled
func (s *HTTPHandlers) enterpriseRequest(w http.ResponseWriter, req *http.Request, handler func(http.ResponseWriter, *http.Request)) {
	if s.canUseAuditLogging() {

		enterpriseResponseWriter := &EnterpriseResponseWriter{
			header: make(map[string][]string),
		}

		compositeResponseWriter := &CompositeResponseWriter{}
		compositeResponseWriter.AddResponseWriter(w)
		compositeResponseWriter.AddResponseWriter(enterpriseResponseWriter)

		// Audit the request
		auditReq := s.auditReq(req)

		// write the response
		enterpriseResponseWriter.SetWriteListener(func(b []byte, statusCode int) {
			s.auditResp(auditReq, statusCode, b)
		})
		handler(compositeResponseWriter, req)
	} else {
		handler(w, req)
	}
}

// canUseAuditLogging checks the agent's config and license backend, returning true if auditing is enabled and the agent
// has a valid license.
func (s *HTTPHandlers) canUseAuditLogging() bool {
	// Checks if AuditLogging is enabled in config
	if s.agent.config.AuditEnabled {
		// Checks if installed license allows AuditLogging
		if err := s.agent.baseDeps.LicenseManager.FeatureCheck(license.FeatureAuditLogging, true, true); err != nil {
			return false
		}
		return true
	} else {
		return false
	}
}

func (s *HTTPHandlers) getEntMetaNS(req *http.Request) string {
	ns := ""
	if headerNamespace := req.Header.Get("X-Consul-Namespace"); headerNamespace != "" {
		ns = headerNamespace
	}
	if queryNs := req.URL.Query().Get("ns"); queryNs != "" {
		ns = queryNs
	}
	if queryNamespace := req.URL.Query().Get("namespace"); queryNamespace != "" {
		ns = queryNamespace
	}

	return ns
}

func (s *HTTPHandlers) getEntPartition(req *http.Request) string {
	partition := ""
	if headerPartition := req.Header.Get("X-Consul-Partition"); headerPartition != "" {
		partition = headerPartition
	}
	if queryAp := req.URL.Query().Get("ap"); queryAp != "" {
		partition = queryAp
	}
	if queryPartition := req.URL.Query().Get("partition"); queryPartition != "" {
		partition = queryPartition
	}

	return partition
}

func (s *HTTPHandlers) parseEntMetaPartition(req *http.Request, meta *acl.EnterpriseMeta) error {
	if p := s.getEntPartition(req); p != "" {
		meta.Partition = p
	}

	if meta.Partition == pbpartition.WildcardName {
		return HTTPError{StatusCode: http.StatusBadRequest, Reason: "Cannot use a wildcard partition with this endpoint"}
	}
	return nil
}

func (s *HTTPHandlers) parseEntMetaNoWildcard(req *http.Request, entMeta *acl.EnterpriseMeta) error {
	ns := s.getEntMetaNS(req)
	if ns == pbnamespace.WildcardName {
		return HTTPError{StatusCode: http.StatusBadRequest, Reason: "Cannot use a wildcard namespace with this endpoint"}
	}
	entMeta.Namespace = ns
	return s.parseEntMetaPartition(req, entMeta)
}

func (s *HTTPHandlers) parseEntMeta(req *http.Request, entMeta *acl.EnterpriseMeta) error {
	entMeta.Namespace = s.getEntMetaNS(req)
	return s.parseEntMetaPartition(req, entMeta)

}

func (s *HTTPHandlers) validateEnterpriseIntentionPartition(logName, partition string) error {
	if partition == structs.WildcardSpecifier {
		return HTTPError{StatusCode: http.StatusBadRequest, Reason: "Invalid " + logName + ": Cannot use a wildcard partition with this endpoint"}
	}

	return nil
}

func (s *HTTPHandlers) validateEnterpriseIntentionNamespace(logName, ns string, wildOK bool) error {
	if ns == structs.WildcardSpecifier {
		if wildOK {
			return nil
		}
		return HTTPError{StatusCode: http.StatusBadRequest, Reason: "Invalid " + logName + ": Cannot use a wildcard namespace with this endpoint"}
	}

	return nil
}

func (s *HTTPHandlers) rewordUnknownEnterpriseFieldError(err error) error {
	return err
}

// auditReq takes an http request, builds an event payload, writes the event,
// and returns the payload for use in downstream events.
func (s *HTTPHandlers) auditReq(req *http.Request) interface{} {
	payload := event.AuditPayload{
		Version:   event.V1,
		Type:      event.HTTPEvent,
		Timestamp: time.Now(),
		Stage:     event.StageStart,
	}

	payloadID, err := uuid.GenerateUUID()
	if err != nil {
		s.agent.logger.Error("could not audit", "error", err, "request", payload)
		return payload
	}
	payload.ID = payloadID

	var headers map[string][]string
	for _, name := range headersToExtract {
		values := req.Header.Values(name)
		if len(values) > 0 {
			if headers == nil {
				headers = make(map[string][]string)
			}
			headers[name] = values
		}
	}

	// Set the request.
	params := redactTokens(req.URL.Query())
	endpoint := req.RequestURI
	method := req.Method
	aReq := event.Request{
		Operation:   method,
		Endpoint:    endpoint,
		UserAgent:   req.UserAgent(),
		RemoteAddr:  req.RemoteAddr,
		Host:        req.Host,
		QueryParams: params,
		Headers:     headers,
		Namespace:   s.getEntMetaNS(req),
		Partition:   s.getEntPartition(req),
	}
	payload.Request = &aReq

	// note(kit): We set all of these fields even if the request is to a machine-only endpoint so we can pass the
	//  request object to auditResp().
	// Skip this event if it's a machine-to-machine API
	if isMachineEndpoint(endpoint) {
		return payload
	}

	if event.ShouldAuditRequestBody(endpoint, method) {
		body, err := io.ReadAll(req.Body)

		req.Body = io.NopCloser(bytes.NewBuffer(body))
		if err != nil {
			s.agent.logger.Error("could not build request body for audit", "err", err)
		}

		if len(body) > 0 {
			reqProcessedBody, err := event.BuildRequestBody(body, endpoint, s.agent.eventer.AuditConfig)
			if err != nil {
				s.agent.logger.Error("could not build request body for audit", "err", err)
			}
			if reqProcessedBody != nil {
				aReq.Data = reqProcessedBody
			}
		}
	}

	var secretID string
	var auth event.Auth
	// set secretID based on the request fields
	s.parseTokenInternal(req, &secretID)
	auth = s.getAuditAuth(secretID)
	payload.Auth = &auth

	s.agent.WriteEvent("audit", payload)
	return payload
}

// auditResp takes the request payload and a response code, converting it into an audit payload and writing the event
func (s *HTTPHandlers) auditResp(reqPayload interface{}, httpCode int, response []byte) {
	// Convert the response struct because we return nil in ce
	req, ok := reqPayload.(event.AuditPayload)
	if !ok {
		s.agent.logger.Error("could not audit", "request", reqPayload)
		return
	}

	// Skip this event if it's a machine-to-machine API
	if isMachineEndpoint(req.Request.Endpoint) {
		return
	}

	uid, err := uuid.GenerateUUID()
	if err != nil {
		s.agent.logger.Error("could not audit", "error", err, "request", reqPayload)
		return
	}

	// note(kit): when we add HTTP headers we should add "reasons" as response error messages
	// reason := resp.Header().Get("X-Consul-Reason")

	aResp := event.Response{
		Status: strconv.FormatInt(int64(httpCode), 10),
	}

	if httpCode != 200 {
		aResp.Error = string(response)
	}

	payload := event.AuditPayload{
		ID:        uid,
		Version:   event.V1,
		Type:      event.HTTPEvent,
		Timestamp: time.Now(),
		Stage:     event.StageComplete,
		Auth:      req.Auth,
		Request:   req.Request,
		Response:  &aResp,
	}
	s.agent.WriteEvent("audit", payload)
}

// getAuditAuth takes a secretID and attempts to resolve it via the agent's ACLResolver. We then serialize everything
// into a struct that can be attached to the audit event payload.
func (s *HTTPHandlers) getAuditAuth(secretID string) event.Auth {
	var auth event.Auth
	var errStr string

	// Fetch our ACLIdentity and handle any errors
	authz, err := s.agent.delegate.ResolveTokenAndDefaultMeta(secretID, nil, nil)
	aclIdentity := authz.ACLIdentity
	if authz.ACLIdentity == nil && err == nil {
		err = fmt.Errorf("aclIdentity is nil")
	}
	if err != nil {
		s.agent.logger.Trace("error occurred while fetching ACLToken for auditing", "error", err)
		auth.Error = "unable to retrieve token"
		return auth
	}

	// Set our AccessorID, which we want to offer for every kind of identity
	accessorID := aclIdentity.ID()
	auth.AccessorID = accessorID
	// convert token not found into an error string
	if accessorID == "" {
		errStr = "resolved identity does not have an AccessorID"
	}

	// Switch based on what kind of identity the secret is
	switch i := aclIdentity.(type) {
	case *structs.ACLToken:
		auth.Description = i.Description
		auth.Error = errStr

		// Replace zeroes with nil so we can elide empty times from json
		var createTime *time.Time
		if !i.CreateTime.IsZero() {
			createTime = &i.CreateTime
		} else {
			// Set createTime nil to elide it from the response
			createTime = nil
		}
		auth.CreateTime = createTime
	case *structs.MSPTokenIdentity:
		auth.Description = "Managed Service Provider Token"
	case *structs.AgentRecoveryTokenIdentity:
		auth.AccessorID = ""
		auth.Description = "Agent Recovery Token"
	default:
	}
	return auth
}

func parseACLAuthMethodEnterpriseMeta(req *http.Request, meta *structs.ACLAuthMethodEnterpriseMeta) error {
	if methodNS := req.URL.Query().Get("authmethod-ns"); methodNS != "" {
		meta.AuthMethodNamespace = methodNS
	}

	return nil
}

// redactToken takes a set of map of query parameters, and returns new map with
// every entry in the token key replaced with "{hidden}"
func redactTokens(params map[string][]string) map[string][]string {
	if tokens, ok := params["token"]; ok {
		// note(kit): This can certainly be done faster, but it's fine for now
		var newTokens []string
		for range tokens {
			newTokens = append(newTokens, "{hidden}")
		}
		params["token"] = newTokens
		return params
	}
	return params
}

// isMachineEndpoint takes a URL and returns true if it encounters a path that is only intended for machine-to-machine
// behavior.
//
// The given endpoint must be a valid URL (ex. http://localhost:8500/) to be able to safely inspect the path, or the function will return false.
func isMachineEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}

	path := u.EscapedPath()

	return strings.Contains(path, "/status") || strings.Contains(path, "/acl/replication")
}

// uiTemplateDataTransform returns an optional uiserver.UIDataTransform to allow
// altering UI data in enterprise.
func (s *HTTPHandlers) uiTemplateDataTransform(data map[string]interface{}) error {
	data["PartitionsEnabled"] = s.agent.baseDeps.LicenseManager.FeatureCheck(license.FeatureAdminPartitions, false, false) == nil
	data["NamespacesEnabled"] = s.agent.baseDeps.LicenseManager.FeatureCheck(license.FeatureNamespaces, false, false) == nil
	data["SSOEnabled"] = s.agent.baseDeps.LicenseManager.FeatureCheck(license.FeatureSSO, false, false) == nil
	return nil
}

// parseConsistencyReadRequest is used to parse the ?consistent query param.
func parseConsistencyReadRequest(resp http.ResponseWriter, req *http.Request, b *pbcommon.ReadRequest) {
	query := req.URL.Query()
	if _, ok := query["consistent"]; ok {
		b.RequireConsistent = true
	}
}
