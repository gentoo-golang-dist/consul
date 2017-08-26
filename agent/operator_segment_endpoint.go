package agent

import (
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
)

// OperatorSegmentList lists the available network segments
func (s *HTTPServer) OperatorSegmentList(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if req.Method != http.MethodGet {
		resp.WriteHeader(http.StatusMethodNotAllowed)
		return nil, nil
	}

	var args structs.DCSpecificRequest
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	var reply []string
	if err := s.agent.RPC("Operator.SegmentList", &args, &reply); err != nil {
		return nil, err
	}

	return reply, nil
}
