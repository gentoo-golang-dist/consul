// +build consulent

package agent

import (
	"bytes"
	"io"
	"net/http"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
)

func (s *HTTPHandlers) operatorLicenseReset(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.LicenseResetRequest
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	var reply api.LicenseReply

	if err := s.agent.RPC("Operator.LicenseReset", &args, &reply); err != nil {
		return nil, err
	}

	if len(reply.Warnings) > 0 {
		return nil, BadRequestError{reply.Warnings[0]}
	}
	return reply, nil
}

func (s *HTTPHandlers) operatorLicensePut(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.LicensePutRequest
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	buf := bytes.NewBuffer(nil)
	if _, err := io.Copy(buf, req.Body); err != nil {
		return nil, err
	}

	args.License = buf.String()

	var reply api.LicenseReply

	if err := s.agent.RPC("Operator.LicensePut", &args, &reply); err != nil {
		return nil, err
	}

	// return a 400 when the new license isn't valid
	if !reply.Valid {
		if len(reply.Warnings) > 0 {
			return nil, BadRequestError{reply.Warnings[0]}
		} else {
			return nil, BadRequestError{"Failed to validate the license"}
		}
	}
	return reply, nil
}

func (s *HTTPHandlers) operatorLicenseGet(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	var args structs.LicenseGetRequest
	s.parseDC(req, &args.Datacenter)
	s.parseToken(req, &args.Token)

	query := req.URL.Query()
	if _, ok := query["signed"]; ok {
		var reply structs.StoredLicense
		if err := s.agent.RPC("Operator.LicenseGetSigned", &args, &reply); err != nil {
			return nil, err
		}
		resp.Write([]byte(reply.Signed))
		return nil, nil
	} else {
		var reply api.LicenseReply
		if err := s.agent.RPC("Operator.LicenseGet", &args, &reply); err != nil {
			return nil, err
		}

		return reply, nil
	}
}

func (s *HTTPHandlers) OperatorLicenseGeneral(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
	switch req.Method {
	case "PUT":
		return s.operatorLicensePut(resp, req)
	case "GET":
		return s.operatorLicenseGet(resp, req)
	case "DELETE":
		return s.operatorLicenseReset(resp, req)
	default:
		return nil, MethodNotAllowedError{req.Method, []string{"PUT", "GET"}}
	}
}
