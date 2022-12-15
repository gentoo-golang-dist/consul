//go:build consulent
// +build consulent

package agent

import (
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
)

func (s *HTTPHandlers) operatorLicenseGet(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.LicenseGetRequest
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	query := req.URL.Query()
	if _, ok := query["signed"]; ok {
		var reply structs.StoredLicense
		if err := s.agent.RPC(req.Context(), "Operator.LicenseGetSigned", &args, &reply); err != nil {
			return nil, err
		}
		resp.Write([]byte(reply.Signed))
		return nil, nil
	} else {
		var reply api.LicenseReply
		if err := s.agent.RPC(req.Context(), "Operator.LicenseGet", &args, &reply); err != nil {
			return nil, err
		}

		return reply, nil
	}
}

func (s *HTTPHandlers) OperatorLicenseGeneral(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	switch req.Method {
	case "GET":
		return s.operatorLicenseGet(resp, req)
	default:
		return nil, MethodNotAllowedError{req.Method, []string{"GET"}}
	}
}
