//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
)

func (s *HTTPHandlers) operatorAuditHash(resp http.ResponseWriter, req *http.Request) (interface{}, error) {

	var args structs.AuditHashRequest

	if err := decodeBody(req.Body, &args); err != nil {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte(fmt.Sprintf("Request decode failed: %v", err)))
		return nil, nil
	}

	if args.Input == "" {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte("Input must be present"))
		return nil, nil
	}

	if !s.agent.eventer.AuditConfig.Enabled {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte("This endpoint is not available when audit logging is disabled"))
		return nil, nil
	}

	var token string
	s.parseToken(req, &token)
	authz, err := s.agent.delegate.ResolveTokenAndDefaultMeta(token, nil, nil)
	if err != nil {
		resp.WriteHeader(http.StatusInternalServerError)
		resp.Write([]byte(fmt.Sprintf("Could not obtain audit hash: %v", err)))
		return err, nil
	}

	// limit endpoint to operator read
	if err := authz.ToAllowAuthorizer().OperatorReadAllowed(nil); err != nil {
		resp.WriteHeader(http.StatusForbidden)
		resp.Write([]byte(fmt.Sprintf("Not authorized to obtain audit hash: %v", err)))
		return err, nil
	}

	res, err := s.agent.getAuditHash(args.Input)
	if err != nil {
		resp.WriteHeader(http.StatusInternalServerError)
		resp.Write([]byte(fmt.Sprintf("Could not obtain audit hash: %v", err)))
		return err, nil
	}

	return structs.AuditHashResponse{Hash: res}, nil
}
