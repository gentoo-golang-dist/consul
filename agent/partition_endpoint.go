// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/consul/lib"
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
	var args pbpartition.PartitionListRequest
	s.parseToken(req, &args.Token)
	s.parseConsistencyReadRequest(resp, req, &args.ReadRequest)

	listResp, err := s.agent.rpcClientPartitions.List(req.Context(), &args)
	if err != nil {
		return nil, err
	}
	defer setMeta(resp, &listResp.QueryMeta)

	// This should never happen as we should always have at least 1 partition but just in case we want to ensure
	// that we never send back a JSON nil but instead an empty array.
	if listResp.Partitions == nil {
		listResp.Partitions = make([]*pbpartition.AdminPartition, 0)
	}

	return listResp.Partitions, nil
}

func (s *HTTPHandlers) PartitionCreate(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	return s.partitionWrite(resp, req, "")
}

func (s *HTTPHandlers) partitionRead(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbpartition.PartitionReadRequest{
		Name: name,
	}
	s.parseToken(req, &args.Token)
	s.parseConsistencyReadRequest(resp, req, &args.ReadRequest)

	readResp, err := s.agent.rpcClientPartitions.Read(req.Context(), &args)
	if err != nil {
		return nil, err
	}
	defer setMeta(resp, &readResp.QueryMeta)

	if readResp.Partition == nil {
		return nil, NotFoundError{Reason: fmt.Sprintf("Partition not found for %q", args.Name)}
	}

	return readResp.Partition, nil
}

func (s *HTTPHandlers) partitionWrite(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	var args pbpartition.PartitionWriteRequest
	s.parseToken(req, &args.Token)

	if req.Body == nil {
		return nil, BadRequestError{Reason: "The Partition definition must be provided in the body"}
	}

	if err := lib.DecodeJSON(req.Body, &args.Partition); err != nil {
		return nil, BadRequestError{Reason: fmt.Sprintf("Partition decoding failed: %v", err)}
	}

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

	out, err := s.agent.rpcClientPartitions.Write(req.Context(), &args)
	if err != nil {
		return nil, err
	}

	return out, nil
}

func (s *HTTPHandlers) partitionDelete(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbpartition.PartitionDeleteRequest{
		Name: name,
	}
	s.parseToken(req, &args.Token)

	_, err := s.agent.rpcClientPartitions.Delete(req.Context(), &args)
	if err != nil {
		return nil, err
	}

	return nil, nil
}
