//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
)

// POST /v1/acl/oidc/auth-url
//
// Request an authorization URL to start an OIDC login flow.
func (s *HTTPHandlers) ACLOIDCAuthURL(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if s.checkACLDisabled() {
		return nil, aclDisabled
	}

	args := &structs.ACLOIDCAuthURLRequest{
		Datacenter: s.agent.config.Datacenter,
		Auth:       &structs.ACLOIDCAuthURLParams{},
	}
	s.parseDC(req, &args.Datacenter)
	if err := s.parseEntMeta(req, &args.Auth.EnterpriseMeta); err != nil {
		return nil, err
	}

	if err := s.rewordUnknownEnterpriseFieldError(lib.DecodeJSON(req.Body, &args.Auth)); err != nil {
		return nil, HTTPError{StatusCode: http.StatusBadRequest, Reason: fmt.Sprintf("Failed to decode request body: %v", err)}
	}

	var out structs.ACLOIDCAuthURLResponse
	if err := s.agent.RPC(req.Context(), "ACL.OIDCAuthURL", args, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// GET /v1/acl/oidc/callback
//
// Callback endpoint to complete an OIDC login.
func (s *HTTPHandlers) ACLOIDCCallback(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if s.checkACLDisabled() {
		return nil, aclDisabled
	}

	args := &structs.ACLOIDCCallbackRequest{
		Datacenter: s.agent.config.Datacenter,
		Auth:       &structs.ACLOIDCCallbackParams{},
	}
	s.parseDC(req, &args.Datacenter)
	if err := s.parseEntMeta(req, &args.Auth.EnterpriseMeta); err != nil {
		return nil, err
	}

	if err := s.rewordUnknownEnterpriseFieldError(lib.DecodeJSON(req.Body, &args.Auth)); err != nil {
		return nil, HTTPError{StatusCode: http.StatusBadRequest, Reason: fmt.Sprintf("Failed to decode request body: %v", err)}
	}

	var out structs.ACLToken
	if err := s.agent.RPC(req.Context(), "ACL.OIDCCallback", args, &out); err != nil {
		return nil, err
	}

	return &out, nil
}
