package structs

import (
   "github.com/hashicorp/consul/agent/license"
)

type LicenseOp uint

const (
   LicenseGet LicenseOp = iota
   LicensePut   
)

type LicenseRequest struct {
   Datacenter string
   Op         LicenseOp
   License    []byte
   
   WriteRequest
}

type LicenseReply struct {
   Valid bool
   License *license.License
   Warnings []string   
}