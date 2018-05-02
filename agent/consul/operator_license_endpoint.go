package consul

import (
   "fmt"
   "github.com/hashicorp/consul/agent/structs"
)

func (op *Operator) LicensePut(args *structs.LicensePutRequest, reply *structs.LicenseReply) error {
   reply.Valid = false
   reply.License = nil
   reply.Warnings = append(reply.Warnings, "LicensePut RPC unimplemented")
   return nil
}

func (op *Operator) LicenseGet(args *structs.LicenseGetRequest, reply *structs.LicenseReply) error {
   reply.Valid = false
   reply.License = nil
   reply.Warnings = append(reply.Warnings, "LicenseGet RPC unimplemented")
   return nil
}