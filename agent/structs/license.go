package structs

import (
   "github.com/hashicorp/consul/agent/license"
)

type LicenseGetRequest struct {
   Datacenter string
   WriteRequest
}

type LicensePutRequest struct {
   Datacenter string
   License    []byte
   
   WriteRequest
}

type LicenseReply struct {
   Valid bool
   License *license.License
   Warnings []string   
}