package structs

import (
   "github.com/hashicorp/consul/agent/license"
)

type LicenseGetRequest struct {
   Datacenter string
   WriteRequest
}

func (req *LicenseGetRequest) RequestDatacenter() string {
   return req.Datacenter
}

type LicensePutRequest struct {
   Datacenter string
   License    string
   
   WriteRequest
}

func (req *LicensePutRequest) RequestDatacenter() string {
   return req.Datacenter
}

type LicenseReply struct {
   Valid bool
   License *license.License
   Warnings []string   
}