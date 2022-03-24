//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbcommongogo"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (s *HTTPHandlers) NamespaceCRUD(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var fn func(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error)

	switch req.Method {
	case "GET":
		fn = s.namespaceRead

	case "PUT":
		fn = s.namespaceWrite

	case "DELETE":
		fn = s.namespaceDelete

	default:
		return nil, MethodNotAllowedError{req.Method, []string{"GET", "PUT", "DELETE"}}
	}

	name := strings.TrimPrefix(req.URL.Path, "/v1/namespace/")
	if name == "" {
		return nil, BadRequestError{Reason: "Missing namespace name"}
	}

	return fn(resp, req, name)
}

func (s *HTTPHandlers) NamespaceList(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args pbnamespace.NamespaceListRequest
	if done := s.parse(resp, req, &args.Datacenter, &args.QueryOptions); done {
		return nil, nil
	}
	var entMeta structs.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}
	args.Partition = entMeta.Partition

	if args.Datacenter == "" {
		args.Datacenter = s.agent.config.Datacenter
	}

	var out pbnamespace.NamespacesResponse
	defer setMetaProtobufGogo(resp, &out.QueryMeta)
	if err := s.agent.RPC("Namespace.List", &args, &out); err != nil {
		return nil, err
	}

	// This should never happen as we should always have at least 1 namespace but just in case we want to ensure
	// that we never send back a JSON nil but instead an empty array.
	if out.Namespaces == nil {
		out.Namespaces = make([]*pbnamespace.Namespace, 0)
	}

	for _, ns := range out.Namespaces {
		if ns.ACLs != nil {
			if ns.ACLs.PolicyDefaults == nil {
				ns.ACLs.PolicyDefaults = make([]pbacl.ACLLink, 0)
			}
			if ns.ACLs.RoleDefaults == nil {
				ns.ACLs.RoleDefaults = make([]pbacl.ACLLink, 0)
			}
		}
	}

	return out.Namespaces, nil
}

func (s *HTTPHandlers) NamespaceCreate(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	return s.namespaceWrite(resp, req, "")
}

func (s *HTTPHandlers) namespaceRead(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbnamespace.NamespaceReadRequest{
		Name: name,
	}
	if done := s.parse(resp, req, &args.Datacenter, &args.QueryOptions); done {
		return nil, nil
	}
	var entMeta structs.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}
	args.Partition = entMeta.Partition

	var out pbnamespace.NamespaceResponse
	defer setMetaProtobufGogo(resp, &out.QueryMeta)

	if err := s.agent.RPC("Namespace.Read", &args, &out); err != nil {
		return nil, err
	}

	if out.Namespace == nil {
		return nil, NotFoundError{Reason: fmt.Sprintf("Namespace not found for %q", args.Name)}
	}

	if out.Namespace.ACLs != nil {
		if out.Namespace.ACLs.PolicyDefaults == nil {
			out.Namespace.ACLs.PolicyDefaults = make([]pbacl.ACLLink, 0)
		}
		if out.Namespace.ACLs.RoleDefaults == nil {
			out.Namespace.ACLs.RoleDefaults = make([]pbacl.ACLLink, 0)
		}
	}

	return out.Namespace, nil
}

func (s *HTTPHandlers) namespaceWrite(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbnamespace.NamespaceWriteRequest{
		TargetDatacenter: pbcommongogo.TargetDatacenter{Datacenter: s.agent.config.Datacenter},
	}
	s.parseToken(req, &args.Token)
	var entMeta structs.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}
	args.Namespace.Partition = entMeta.Partition

	if req.Body == nil {
		return nil, BadRequestError{Reason: "The Namespace definition must be provided in the body"}
	}

	if err := lib.DecodeJSON(req.Body, &args.Namespace); err != nil {
		return nil, BadRequestError{Reason: fmt.Sprintf("Namespace decoding failed: %v", err)}
	}

	if name != "" {
		if args.Namespace.Name == "" {
			// copy the name from the URL when the name is empty within the definition
			args.Namespace.Name = name
		} else if name != args.Namespace.Name {
			return nil, BadRequestError{Reason: fmt.Sprintf("Namespace name in the payload ( %q ) and URL ( %q ) do not match.", args.Namespace.Name, name)}
		}
	} else if args.Namespace.Name == "" {
		return nil, BadRequestError{Reason: "Namespace name is required in the payload when creating a new namespace."}
	}

	var out pbnamespace.Namespace
	if err := s.agent.RPC("Namespace.Write", &args, &out); err != nil {
		return nil, err
	}

	if out.ACLs != nil {
		if out.ACLs.PolicyDefaults == nil {
			out.ACLs.PolicyDefaults = make([]pbacl.ACLLink, 0)
		}
		if out.ACLs.RoleDefaults == nil {
			out.ACLs.RoleDefaults = make([]pbacl.ACLLink, 0)
		}
	}

	return &out, nil
}

func (s *HTTPHandlers) namespaceDelete(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbnamespace.NamespaceDeleteRequest{
		Name:             name,
		TargetDatacenter: pbcommongogo.TargetDatacenter{Datacenter: s.agent.config.Datacenter},
	}
	s.parseToken(req, &args.Token)
	var entMeta structs.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}
	args.Partition = entMeta.Partition

	var ignored struct{}
	if err := s.agent.RPC("Namespace.Delete", &args, &ignored); err != nil {
		return nil, err
	}

	return nil, nil
}

func setMetaProtobufGogo(resp http.ResponseWriter, queryMeta *pbcommongogo.QueryMeta) {
	qm := new(structs.QueryMeta)
	pbcommongogo.QueryMetaToStructs(queryMeta, qm)
	setMeta(resp, qm)
}
