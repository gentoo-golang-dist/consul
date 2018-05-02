package consul

import (
   "github.com/hashicorp/consul/acl"
   "github.com/hashicorp/consul/agent/structs"
)

func (op *Operator) LicensePut(args *structs.LicensePutRequest, reply *structs.LicenseReply) error {
   if done, err := op.srv.forward("Operator.LicensePut", args, args, reply); done {
      return err
   }
   
   // Operator write access is required in order to update the license
   rule, err := op.srv.resolveToken(args.Token)
   if err != nil {
      return err
   }
   
   if rule != nil && !rule.OperatorWrite() {
      return acl.ErrPermissionDenied
   }
   
   reply.Valid = false
   reply.License = nil
   reply.Warnings = append(reply.Warnings, "LicensePut RPC unimplemented")
   return nil
}

func (op *Operator) LicenseGet(args *structs.LicenseGetRequest, reply *structs.LicenseReply) error {
    if done, err := op.srv.forward("Operator.LicenseGet", args, args, reply); done {
      return err
   }
   
   // Operator read access is required in order to read the license
   rule, err := op.srv.resolveToken(args.Token)
   if err != nil {
      return err
   }
   
   if rule != nil && !rule.OperatorWrite() {
      return acl.ErrPermissionDenied
   }
   
   reply.Valid = false
   reply.License = nil
   reply.Warnings = append(reply.Warnings, "LicenseGet RPC unimplemented")
   return nil
}