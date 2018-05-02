package api

import (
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

func (op *Operator) LicensePut(license string, opts * WriteOptions, ) (*LicenseReply, error) {
   var reply LicenseReply
   if _, err := op.c.write("/v1/operator/license", license, &reply, opts); err != nil {
      return nil, err
   } else {
      return &reply, nil
   }
}