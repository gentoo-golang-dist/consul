// +build consulent

package agent

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/go-uuid"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
)

func (s *HTTPServer) parseEntMetaNS(req *http.Request) string {
	ns := ""
	if headerNS := req.Header.Get("X-Consul-Namespace"); headerNS != "" {
		ns = headerNS
	}
	if queryNS := req.URL.Query().Get("ns"); queryNS != "" {
		ns = queryNS
	}

	return ns
}

func (s *HTTPServer) parseEntMetaNoWildcard(req *http.Request, entMeta *structs.EnterpriseMeta) error {
	ns := s.parseEntMetaNS(req)
	if ns == agentpb.NamespaceWildcardName {
		return BadRequestError{Reason: "Cannot use a wildcard namespace with this endpoint"}
	}

	entMeta.Namespace = ns
	return nil
}

func (s *HTTPServer) parseEntMeta(req *http.Request, entMeta *structs.EnterpriseMeta) error {
	entMeta.Namespace = s.parseEntMetaNS(req)
	return nil
}

func (s *HTTPServer) rewordUnknownEnterpriseFieldError(err error) error {
	return err
}

func (s *HTTPServer) addEnterpriseHTMLTemplateVars(vars map[string]interface{}) {
	vars["NamespacesEnabled"] = s.agent.delegate.FeatureCheck(license.FeatureNamespaces, true, false) == nil
	vars["SSOEnabled"] = s.agent.delegate.FeatureCheck(license.FeatureSSO, true, false) == nil
}

func parseACLAuthMethodEnterpriseMeta(req *http.Request, meta *structs.ACLAuthMethodEnterpriseMeta) error {
	if methodNS := req.URL.Query().Get("authmethod-ns"); methodNS != "" {
		meta.AuthMethodNamespace = methodNS
	}

	return nil
}

// auditReq takes an http request, builds an event payload, writes the event, and returns the payload for use in
//  downstream events.
func (s *HTTPServer) auditReq(req *http.Request) interface{} {
	payload := event.AuditPayload{
		// todo(kit): Swap these when we go to GA
		// Version:   event.V1,
		Version:   event.VBeta,
		Type:      event.HTTPEvent,
		Timestamp: time.Now(),
		Stage:     "OperationStart",
	}

	payloadID, err := uuid.GenerateUUID()
	if err != nil {
		s.agent.logger.Error("could not audit", "error", err, "request", payload)
		return payload
	}
	payload.ID = payloadID

	// Set the request.
	params := redactTokens(req.URL.Query())
	aReq := event.Request{
		Operation:   req.Method,
		Endpoint:    req.RequestURI,
		UserAgent:   req.UserAgent(),
		RemoteAddr:  req.RemoteAddr,
		Host:        req.Host,
		QueryParams: params,
	}
	payload.Request = &aReq

	// note(kit): We set all of these fields even if the request is to machine endpoint so that way we can pass the
	//  request endpoint value to auditResp().
	// Skip this event if it's a machine-to-machine API
	if isMachineEndpoint(req.RequestURI) {
		return payload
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
func (s *HTTPServer) auditResp(reqPayload interface{}, httpCode int) {
	// Convert the response struct because we return nil in oss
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

	payload := event.AuditPayload{
		ID:        uid,
		Version:   event.VBeta,
		Type:      event.HTTPEvent,
		Timestamp: time.Now(),
		Stage:     "OperationComplete",
		Auth:      req.Auth,
		Request:   req.Request,
		Response:  &aResp,
	}
	s.agent.WriteEvent("audit", payload)
}

func (s *HTTPServer) getAuditAuth(secretID string) event.Auth {

	// We need a secretID to resolve the token
	if secretID != "" {
		var auth event.Auth
		var errStr string
		var accessorID string

		// Fetch our ACLIdentity and handle any errors
		// REVIEW(kit): Should we handle the first bool arg here? I couldn't figure out if not-ok + no error is a viable
		//  case to handle
		_, aclIdentity, err := s.agent.resolveIdentityFromToken(secretID)
		if err != nil {
			s.agent.logger.Error("error occurred while fetching ACLToken for auditing", "error", err)
		}

		// Set our AccessorID, which we want to offer for every kind of identity
		accessorID = aclIdentity.ID()
		auth.AccessorID = accessorID
		// convert token not found into an error string
		if accessorID == "" {
			errStr = "unable to retrieve token"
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

			// note(kit): We don't offer a default here, because in we cover the default auth payload above is covered above this switch
			//
		}
		return auth
	} else {
		// note(kit): We may want to interpret various events, e.g. bootstrapping, as being valid without a token.
		//  Error here is working more as a behavioral description than an _error_. We could set the description, but
		//  then we're punning on a field for the token to describe the auth object. Probably fine as-is.
		// Return an empty token because we weren't given a secretID
		return event.Auth{
			Error: "no token given",
		}
	}
}

// getAuditAuth takes a secretID, resolves its fields into a token, and returns an audit auth object.
func (s *HTTPServer) getAuditAuthNoCache(secretID string) event.Auth {
	// We need a secretID to resolve the token
	if secretID != "" {

		// Construct our request
		args := structs.ACLTokenGetRequest{
			Datacenter:  s.agent.config.Datacenter,
			TokenID:     secretID,
			TokenIDType: structs.ACLTokenSecret,
		}
		if args.Datacenter == "" {
			args.Datacenter = s.agent.config.Datacenter
		}
		args.QueryOptions.MinQueryIndex = 0 // Do not allow blocking

		// Request the full token
		var out structs.ACLTokenResponse
		err := s.agent.delegate.RPC("ACL.TokenRead", &args, &out)
		if err != nil {
			s.agent.logger.Error("error occurred while fetching ACLToken for auditing", "error", err)
		}

		// Store the token value off the response
		var token structs.ACLToken
		if out.Token != nil {
			token = *out.Token
		}

		// Interpret the RPC response struct
		// convert token not found into an error string
		var errStr string
		accessorID := token.AccessorID
		if accessorID == "" {
			errStr = "unable to retrieve token"
		}
		// Replace zeroes with nil so we can elide empty times from json
		var createTime *time.Time
		if !token.CreateTime.IsZero() {
			createTime = &token.CreateTime
		} else {
			// Set createTime nil to elide it from the response
			createTime = nil
		}

		// Assign response to our auditing auth struct
		return event.Auth{
			AccessorID:  accessorID,
			Description: token.Description,
			CreateTime:  createTime,
			Namespace:   token.Namespace,
			AuthMethod:  token.AuthMethod,
			Type:        token.Type,
			Policies:    token.Policies,
			Roles:       token.Roles,
			Error:       errStr,
		}
	} else {
		// note(kit): We may want to interpret various events, e.g. bootstrapping, as being valid without a token.
		//  Error here is working more as a behavioral description than an _error_. We could set the description, but
		//  then we're punning on a field for the token to describe the auth object. Probably fine as-is.
		// Return an empty token because we weren't given a secretID
		return event.Auth{
			Error: "no token given",
		}
	}
}

// redactToken takes a set of map of query parameters, and returns new map with every entry in the token key replaced
//  with "{hidden}"
func redactTokens(params map[string][]string) map[string][]string {
	if tokens, ok := params["token"]; ok {
		// note(kit): This can certainly be done faster, but it's fine
		var newTokens []string
		for range tokens {
			newTokens = append(newTokens, "{hidden}")
		}
		params["token"] = newTokens
		return params
	}
	return params
}

// isMachineEndpoint takes a URL and returns false if it encounters a path that is only intended for machine-to-machine
// behavior.
func isMachineEndpoint(endpoint string) bool {
	return strings.Contains(endpoint, "/status") ||
		strings.Contains(endpoint, "/acl/replication")

}
