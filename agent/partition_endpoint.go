//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbpartition"
)

var fn func(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error)

func (s *HTTPHandlers) PartitionCRUD(resp http.ResponseWriter, req *http.Request) (interface{}, error) {

	switch req.Method {
	case "GET":
		fn = s.partitionRead

	case "PUT":
		fn = s.partitionWrite

	case "DELETE":
		fn = s.partitionDelete

	default:
		return nil, MethodNotAllowedError{req.Method, []string{"GET", "PUT", "DELETE"}}
	}

	name := strings.TrimPrefix(req.URL.Path, "/v1/partition/")
	if name == "" {
		return nil, BadRequestError{Reason: "Missing partition name"}
	}

	return fn(resp, req, name)
}

func (s *HTTPHandlers) PartitionList(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	args := pbpartition.PartitionListRequest{
		TargetDatacenter: &pbcommon.TargetDatacenter{},
		ReadRequest:      &pbcommon.ReadRequest{},
	}
	s.parseToken(req, &args.ReadRequest.Token)
	s.parseDC(req, &args.TargetDatacenter.Datacenter)
	parseConsistencyReadRequest(resp, req, args.ReadRequest)

	listResp, err := s.agent.rpcClientPartitions.List(req.Context(), &args)
	if err != nil {
		return nil, err
	}

	setMetaProtobuf(resp, listResp.QueryMeta)

	return listResp.ToAPI(), nil
}

func (s *HTTPHandlers) PartitionCreate(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	return s.partitionWrite(resp, req, "")
}

func (s *HTTPHandlers) partitionRead(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbpartition.PartitionReadRequest{
		Name:             name,
		ReadRequest:      &pbcommon.ReadRequest{},
		TargetDatacenter: &pbcommon.TargetDatacenter{},
	}
	s.parseToken(req, &args.ReadRequest.Token)
	s.parseDC(req, &args.TargetDatacenter.Datacenter)
	parseConsistencyReadRequest(resp, req, args.ReadRequest)

	readResp, err := s.agent.rpcClientPartitions.Read(req.Context(), &args)
	if err != nil {
		return nil, err
	}

	setMetaProtobuf(resp, readResp.QueryMeta)

	if readResp.Partition == nil {
		return nil, NotFoundError{Reason: fmt.Sprintf("Partition not found for %q", args.Name)}
	}

	return readResp.Partition.ToAPI(), nil
}

func (s *HTTPHandlers) partitionWrite(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbpartition.PartitionWriteRequest{
		TargetDatacenter: &pbcommon.TargetDatacenter{},
		WriteRequest:     &pbcommon.WriteRequest{},
	}
	s.parseToken(req, &args.WriteRequest.Token)
	s.parseDC(req, &args.TargetDatacenter.Datacenter)

	if req.Body == nil {
		return nil, BadRequestError{Reason: "The Partition definition must be provided in the body"}
	}

	apiPartition := &api.Partition{}
	if err := lib.DecodeJSON(req.Body, apiPartition); err != nil {
		return nil, BadRequestError{Reason: fmt.Sprintf("Partition decoding failed: %v", err)}
	}
	args.Partition = pbpartition.PartitionFromAPI(apiPartition)

	if name != "" {
		if args.Partition.Name == "" {
			// copy the name from the URL when the name is empty within the definition
			args.Partition.Name = name
		} else if name != args.Partition.Name {
			return nil, BadRequestError{Reason: fmt.Sprintf("Partition name in the payload ( %q ) and URL ( %q ) do not match.", args.Partition.Name, name)}
		}
	} else if args.Partition.Name == "" {
		return nil, BadRequestError{Reason: "Partition name is required in the payload when creating a new partition."}
	}

	p, err := s.agent.rpcClientPartitions.Write(req.Context(), &args)
	return p.ToAPI(), err
}

func (s *HTTPHandlers) partitionDelete(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbpartition.PartitionDeleteRequest{
		Name:             name,
		WriteRequest:     &pbcommon.WriteRequest{},
		TargetDatacenter: &pbcommon.TargetDatacenter{},
	}
	s.parseToken(req, &args.WriteRequest.Token)
	s.parseDC(req, &args.TargetDatacenter.Datacenter)

	_, err := s.agent.rpcClientPartitions.Delete(req.Context(), &args)
	return nil, err
}

// TODO Move this to a shared file once gogo is gone.
func setMetaProtobuf(resp http.ResponseWriter, queryMeta *pbcommon.QueryMeta) {
	qm := new(structs.QueryMeta)
	pbcommon.QueryMetaToStructs(queryMeta, qm)
	setMeta(resp, qm)
}
