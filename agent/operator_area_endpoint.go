//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
)

const (
	operatorAreaJoinSuffix    = "/join"
	operatorAreaMembersSuffix = "/members"
)

// areaCreateResponse is used to wrap the area ID.
type areaCreateResponse struct {
	ID types.AreaID
}

// operatorAreaCreate makes a new network area.
func (s *HTTPHandlers) operatorAreaCreate(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.AreaRequest
	args.Op = structs.AreaCreate
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)
	if err := decodeBody(req.Body, &args.Area); err != nil {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte(fmt.Sprintf("Request decode failed: %v", err)))
		return nil, nil
	}

	if args.Area.ID != "" {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte("ID must be empty when creating a new area"))
		return nil, nil
	}

	if args.Area.RetryJoin == nil {
		args.Area.RetryJoin = make([]string, 0)
	}

	var reply types.AreaID
	if err := s.agent.RPC(req.Context(), "Operator.AreaApply", &args, &reply); err != nil {
		return nil, err
	}
	return areaCreateResponse{reply}, nil
}

// operatorAreaUpdate updates a network area.
func (s *HTTPHandlers) operatorAreaUpdate(areaID types.AreaID, resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if areaID == "" {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte("ID must be provided when updating an area"))
		return nil, nil
	}

	var args structs.AreaRequest
	args.Op = structs.AreaUpdate
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)
	if err := decodeBody(req.Body, &args.Area); err != nil {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte(fmt.Sprintf("Request decode failed: %v", err)))
		return nil, nil
	}

	args.Area.ID = areaID
	if args.Area.RetryJoin == nil {
		args.Area.RetryJoin = make([]string, 0)
	}

	var reply types.AreaID
	if err := s.agent.RPC(req.Context(), "Operator.AreaApply", &args, &reply); err != nil {
		return nil, err
	}
	return areaCreateResponse{reply}, nil
}

// operatorAreaList lists all available network areas.
func (s *HTTPHandlers) operatorAreaList(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.DCSpecificRequest
	if done := s.parse(resp, req, &args.Datacenter, &args.QueryOptions); done {
		return nil, nil
	}

	var reply structs.IndexedAreas
	if err := s.agent.RPC(req.Context(), "Operator.AreaList", &args, &reply); err != nil {
		return nil, err
	}

	if reply.Areas == nil {
		reply.Areas = make(structs.Areas, 0)
	}
	return reply.Areas, nil
}

// OperatorAreaGeneral handles all the general /area operations, like creating
// and listing areas.
func (s *HTTPHandlers) OperatorAreaGeneral(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if err := s.agent.baseDeps.LicenseManager.FeatureCheck(license.FeatureAdvancedFederation, false, true); err != nil {
		return nil, err
	}

	switch req.Method {
	case "POST":
		return s.operatorAreaCreate(resp, req)

	case "GET":
		return s.operatorAreaList(resp, req)

	default:
		return nil, MethodNotAllowedError{req.Method, []string{"POST", "GET"}}
	}
}

// operatorAreaGet retrieves a specific network area.
func (s *HTTPHandlers) operatorAreaGet(areaID types.AreaID, resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.AreaSpecificRequest
	args.ID = areaID
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	var reply structs.IndexedAreas
	if err := s.agent.RPC(req.Context(), "Operator.AreaGet", &args, &reply); err != nil {
		return nil, err
	}

	if len(reply.Areas) < 1 {
		resp.WriteHeader(http.StatusNotFound)
		return nil, nil
	}

	return reply.Areas, nil
}

// operatorAreaMembers retrieves the Serf information about the members
// in a specific network area.
func (s *HTTPHandlers) operatorAreaMembers(areaID types.AreaID, resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.AreaSpecificRequest
	args.ID = areaID
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	var reply structs.AreaMembersResponse
	if err := s.agent.RPC(req.Context(), "Operator.AreaMembers", &args, &reply); err != nil {
		return nil, err
	}

	if reply.Area == nil {
		resp.WriteHeader(http.StatusNotFound)
		return nil, nil
	}

	if reply.Members == nil {
		reply.Members = make(structs.SerfMembers, 0)
	}
	return reply.Members, nil
}

// operatorAreaDelete deletes a network area.
func (s *HTTPHandlers) operatorAreaDelete(areaID types.AreaID, resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.AreaRequest
	args.Op = structs.AreaDelete
	args.Area = &structs.Area{ID: areaID}
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	var reply types.AreaID
	if err := s.agent.RPC(req.Context(), "Operator.AreaApply", &args, &reply); err != nil {
		return nil, err
	}
	return nil, nil
}

// operatorAreaJoin attempts to join a list of servers into a network area.
func (s *HTTPHandlers) operatorAreaJoin(areaID types.AreaID, resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.AreaSpecificRequest
	args.ID = areaID
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)
	if err := decodeBody(req.Body, &args.Join); err != nil {
		resp.WriteHeader(http.StatusBadRequest)
		resp.Write([]byte(fmt.Sprintf("Request decode failed: %v", err)))
		return nil, nil
	}

	var reply structs.AreaJoinResponse
	if err := s.agent.RPC(req.Context(), "Operator.AreaJoin", &args, &reply); err != nil {
		return nil, err
	}

	if reply.Area == nil {
		resp.WriteHeader(http.StatusNotFound)
		return nil, nil
	}
	if reply.Results == nil {
		reply.Results = make([]*structs.AreaJoinResult, 0)
	}
	return reply.Results, nil
}

// OperatorAreaSpecific handles all the specific /area/<id> operations like
// querying or deleting network areas.
func (s *HTTPHandlers) OperatorAreaSpecific(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	if err := s.agent.baseDeps.LicenseManager.FeatureCheck(license.FeatureAdvancedFederation, false, true); err != nil {
		return nil, err
	}

	path := req.URL.Path
	rawID := strings.TrimPrefix(req.URL.Path, "/v1/operator/area/")
	rawID = strings.TrimSuffix(rawID, operatorAreaJoinSuffix)
	rawID = strings.TrimSuffix(rawID, operatorAreaMembersSuffix)

	areaID := types.AreaID(rawID)

	switch {
	case strings.HasSuffix(path, operatorAreaMembersSuffix):
		if req.Method != "GET" {
			return nil, MethodNotAllowedError{req.Method, []string{"GET"}}
		}
		return s.operatorAreaMembers(areaID, resp, req)

	case strings.HasSuffix(path, operatorAreaJoinSuffix):
		if req.Method != "PUT" {
			return nil, MethodNotAllowedError{req.Method, []string{"PUT"}}
		}
		return s.operatorAreaJoin(areaID, resp, req)

	case req.Method == "GET":

		return s.operatorAreaGet(areaID, resp, req)

	case req.Method == "DELETE":
		return s.operatorAreaDelete(areaID, resp, req)

	case req.Method == "PUT":
		return s.operatorAreaUpdate(areaID, resp, req)

	default:
		return nil, MethodNotAllowedError{req.Method, []string{"PUT", "DELETE", "GET"}}
	}
}
