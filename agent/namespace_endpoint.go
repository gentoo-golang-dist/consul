//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/private/pbacl"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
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
		return nil, HTTPError{StatusCode: http.StatusBadRequest, Reason: "Missing namespace name"}
	}

	return fn(resp, req, name)
}

func (s *HTTPHandlers) NamespaceList(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	args := pbnamespace.NamespaceListRequest{
		TargetDatacenter: &pbcommon.TargetDatacenter{},
		QueryOptions:     &pbcommon.QueryOptions{},
	}
	if done := s.parse(resp, req, &args.TargetDatacenter.Datacenter, args.QueryOptions); done {
		return nil, nil
	}
	var entMeta acl.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}
	args.Partition = entMeta.Partition

	if args.TargetDatacenter.Datacenter == "" {
		args.TargetDatacenter.Datacenter = s.agent.config.Datacenter
	}

	out := pbnamespace.NamespacesResponse{
		QueryMeta: &pbcommon.QueryMeta{},
	}
	defer setMetaProtobuf(resp, out.QueryMeta)
	if err := s.agent.RPC(req.Context(), "Namespace.List", &args, &out); err != nil {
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
				ns.ACLs.PolicyDefaults = make([]*pbacl.ACLLink, 0)
			}
			if ns.ACLs.RoleDefaults == nil {
				ns.ACLs.RoleDefaults = make([]*pbacl.ACLLink, 0)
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
		Name:             name,
		TargetDatacenter: &pbcommon.TargetDatacenter{},
		QueryOptions:     &pbcommon.QueryOptions{},
	}
	if done := s.parse(resp, req, &args.TargetDatacenter.Datacenter, args.QueryOptions); done {
		return nil, nil
	}
	var entMeta acl.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}
	args.Partition = entMeta.Partition

	out := pbnamespace.NamespaceResponse{
		Namespace: &pbnamespace.Namespace{},
		QueryMeta: &pbcommon.QueryMeta{},
	}
	defer setMetaProtobuf(resp, out.QueryMeta)

	if err := s.agent.RPC(req.Context(), "Namespace.Read", &args, &out); err != nil {
		return nil, err
	}

	if out.Namespace == nil {
		return nil, HTTPError{StatusCode: http.StatusNotFound, Reason: fmt.Sprintf("Namespace not found for %q", args.Name)}
	}

	if out.Namespace.ACLs != nil {
		if out.Namespace.ACLs.PolicyDefaults == nil {
			out.Namespace.ACLs.PolicyDefaults = make([]*pbacl.ACLLink, 0)
		}
		if out.Namespace.ACLs.RoleDefaults == nil {
			out.Namespace.ACLs.RoleDefaults = make([]*pbacl.ACLLink, 0)
		}
	}

	return out.Namespace.ToAPI(), nil
}

func (s *HTTPHandlers) namespaceWrite(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbnamespace.NamespaceWriteRequest{
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: s.agent.config.Datacenter},
		WriteRequest:     &pbcommon.WriteRequest{},
		Namespace:        &pbnamespace.Namespace{},
	}
	s.parseToken(req, &args.WriteRequest.Token)

	if req.Body == nil {
		return nil, HTTPError{StatusCode: http.StatusBadRequest, Reason: "The Namespace definition must be provided in the body"}
	}

	var entMeta acl.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}

	apiNamespace := &api.Namespace{Partition: entMeta.Partition}
	if err := lib.DecodeJSON(req.Body, apiNamespace); err != nil {
		return nil, HTTPError{StatusCode: http.StatusBadRequest, Reason: fmt.Sprintf("Namespace decoding failed: %v", err)}
	}
	args.Namespace = pbnamespace.NamespaceFromAPI(apiNamespace)

	if name != "" {
		if args.Namespace.Name == "" {
			// copy the name from the URL when the name is empty within the definition
			args.Namespace.Name = name
		} else if name != args.Namespace.Name {
			return nil, HTTPError{StatusCode: http.StatusBadRequest, Reason: fmt.Sprintf("Namespace name in the payload ( %q ) and URL ( %q ) do not match.", args.Namespace.Name, name)}
		}
	} else if args.Namespace.Name == "" {
		return nil, HTTPError{StatusCode: http.StatusBadRequest, Reason: "Namespace name is required in the payload when creating a new namespace."}
	}

	out := &pbnamespace.Namespace{
		ACLs: &pbnamespace.NamespaceACLConfig{},
	}
	if err := s.agent.RPC(req.Context(), "Namespace.Write", &args, &out); err != nil {
		return nil, err
	}

	if out.ACLs != nil {
		if out.ACLs.PolicyDefaults == nil {
			out.ACLs.PolicyDefaults = make([]*pbacl.ACLLink, 0)
		}
		if out.ACLs.RoleDefaults == nil {
			out.ACLs.RoleDefaults = make([]*pbacl.ACLLink, 0)
		}
	}

	return out.ToAPI(), nil
}

func (s *HTTPHandlers) namespaceDelete(resp http.ResponseWriter, req *http.Request, name string) (interface{}, error) {
	args := pbnamespace.NamespaceDeleteRequest{
		Name:             name,
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: s.agent.config.Datacenter},
		WriteRequest:     &pbcommon.WriteRequest{},
	}
	s.parseToken(req, &args.WriteRequest.Token)
	var entMeta acl.EnterpriseMeta
	if err := s.parseEntMetaPartition(req, &entMeta); err != nil {
		return nil, err
	}
	args.Partition = entMeta.Partition

	var ignored struct{}
	if err := s.agent.RPC(req.Context(), "Namespace.Delete", &args, &ignored); err != nil {
		return nil, err
	}

	return nil, nil
}
