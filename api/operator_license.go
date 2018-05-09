package api

import (
   "io/ioutil"
   "strings"
   "github.com/hashicorp/consul/agent/license"
)

type LicenseReply struct {
   Valid    bool
   License  *license.License
   Warnings []string
}

func (op *Operator) LicenseGet(q * QueryOptions) (*LicenseReply, error) {
   var reply LicenseReply
   if _, err := op.c.query("/v1/operator/license", &reply, q); err != nil {
      return nil, err
   } else {
      return &reply, nil
   }
}

func (op *Operator) LicenseGetSigned(q * QueryOptions) (string, error) {
   r := op.c.newRequest("GET", "/v1/operator/license")
   r.params.Set("signed", "1")
   r.setQueryOptions(q)
   _, resp, err := requireOK(op.c.doRequest(r))
   if err != nil {
      return "", err
   }
   defer resp.Body.Close()
   
   data, err := ioutil.ReadAll(resp.Body)
   if err != nil {
      return "", err
   }
   
   return string(data), nil
}

func (op *Operator) LicensePut(license string, opts * WriteOptions) (*LicenseReply, error) {
   var reply LicenseReply
   r := op.c.newRequest("PUT", "/v1/operator/license")
   r.setWriteOptions(opts)
   r.body = strings.NewReader(license)
   _, resp, err := requireOK(op.c.doRequest(r))
   if err != nil {
      return nil, err
   }
   defer resp.Body.Close()
   
   if err := decodeBody(resp, &reply); err != nil {
      return nil, err
   }
   
   return &reply, nil
}