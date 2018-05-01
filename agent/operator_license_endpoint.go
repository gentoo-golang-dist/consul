package agent

import (
   "fmt"
   "net/http"
)

func (s *HTTPServer) operatorLicensePut(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
   return nil, fmt.Errorf("PUT /operator/license unimplemented")
}

func (s *HTTPServer) operatorLicenseGet(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
   return nil, fmt.Errorf("GET /operator/license unimplemented")
}

func (s *HTTPServer) OperatorLicenseGeneral(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
   switch req.Method {
   case "PUT":
      return s.operatorLicensePut(resp, req)
   case "GET":
      return s.operatorLicenseGet(resp, req)
   default:
      return nil, MethodNotAllowedError{req.Method, []string{"PUT", "GET"}}
   }
}