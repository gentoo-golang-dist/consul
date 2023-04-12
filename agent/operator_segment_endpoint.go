//go:build consulent
// +build consulent

package agent

import (
	"net/http"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/structs"
)

// OperatorSegmentList lists the available network segments
func (s *HTTPHandlers) OperatorSegmentList(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if err := s.agent.baseDeps.LicenseManager.FeatureCheck(license.FeatureNetworkSegments, false, true); err != nil {
		return nil, err
	}

	if req.Method != http.MethodGet {
		return nil, MethodNotAllowedError{req.Method, []string{"GET"}}
	}

	var args structs.DCSpecificRequest
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	var reply []string
	if err := s.agent.RPC(req.Context(), "Operator.SegmentList", &args, &reply); err != nil {
		return nil, err
	}

	return reply, nil
}
