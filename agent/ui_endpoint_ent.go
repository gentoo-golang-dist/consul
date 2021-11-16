//go:build consulent
// +build consulent

package agent

import (
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
)

func (s *HTTPHandlers) UIOIDCAuthMethods(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if s.checkACLDisabled(resp, req) {
		return nil, nil
	}

	args := structs.DCSpecificRequest{}
	if err := s.parseEntMetaNoWildcard(req, &args.EnterpriseMeta); err != nil {
		return nil, err
	}
	if done := s.parse(resp, req, &args.Datacenter, &args.QueryOptions); done {
		return nil, nil
	}

	var out structs.InternalOIDCAuthMethodListResponse
	defer setMeta(resp, &out.QueryMeta)
	if err := s.agent.RPC("Internal.OIDCAuthMethods", &args, &out); err != nil {
		return nil, err
	}

	if out.AuthMethods == nil {
		out.AuthMethods = make(structs.InternalOIDCAuthMethods, 0)
	}

	return out.AuthMethods, nil
}
