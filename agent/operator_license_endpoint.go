package agent

import (
   "bytes"
   "io"
   "net/http"
   
   "github.com/hashicorp/consul/agent/structs"
   "github.com/hashicorp/consul/api"
)

func (s *HTTPServer) operatorLicensePut(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
   var args structs.LicensePutRequest
   s.parseDC(req, &args.Datacenter)
   s.parseToken(req, &args.Token)
   
   buf := bytes.NewBuffer(nil)
   if _, err := io.Copy(buf, req.Body); err != nil {
      return nil, err
   }
   
   args.License = buf.String()
   
   var rpcReply structs.StoredLicense
   
   if err := s.agent.RPC("Operator.LicensePut", &args, &rpcReply); err != nil {
      return nil, err
   }
   
   reply := api.LicenseReply{Valid: rpcReply.Valid, License: rpcReply.License, Warnings: rpcReply.Warnings}
   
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

func (s *HTTPServer) operatorLicenseGet(resp http.ResponseWriter, req *http.Request) (interface{}, error) {
   var args structs.LicenseGetRequest
   s.parseDC(req, &args.Datacenter)
   s.parseToken(req, &args.Token)
   
   var rpcReply structs.StoredLicense
   
   if err := s.agent.RPC("Operator.LicenseGet", &args, &rpcReply); err != nil {
      return nil, err
   }
   
   reply := api.LicenseReply{Valid: rpcReply. Valid, License: rpcReply.License, Warnings: rpcReply.Warnings}
   
   return reply, nil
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