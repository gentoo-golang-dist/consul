package structs

import (
   "github.com/hashicorp/consul/agent/license"
)


type StoredLicense struct {
   Valid   bool
   Signed  string
   License *license.License
   Warnings []string
   RaftIndex
}

type LicenseGetRequest struct {
   Datacenter string
   QueryOptions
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