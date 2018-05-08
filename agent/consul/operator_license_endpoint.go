package consul

import (
   "github.com/hashicorp/consul/acl"
   "github.com/hashicorp/consul/agent/structs"
)

func (op * Operator) getStoredLicense(reply * structs.StoredLicense) error {
   _, lic, err := op.srv.fsm.State().License(nil)
   if err != nil {
      op.srv.logger.Printf("[ERR] license: failed to retrieve license from the state store")
      return err
   } else if lic != nil {
      *reply = *lic
   } else {
      reply.Valid = false
      reply.License = nil
      reply.Signed = ""
      reply.Warnings = append(reply.Warnings, "No license has been set")
   }
   return nil
}

func (op *Operator) LicensePut(args *structs.LicensePutRequest, reply *structs.StoredLicense) error {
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
      
   err = op.srv.licenseManager.SetLicense(args.License)
   if err != nil {
      reply.Valid = false
      reply.License = nil
      reply.Warnings = append(reply.Warnings, err.Error())
      // TODO - should we error here instead of putting the error into the Warnings array
      return nil
   } else {
      return op.getStoredLicense(reply)
   }
}

func (op *Operator) LicenseGet(args *structs.LicenseGetRequest, reply *structs.StoredLicense) error {
    if done, err := op.srv.forward("Operator.LicenseGet", args, args, reply); done {
      return err
   }
   
   // TODO: Not sure getting the license can require an operator token if we want license propagation to work
   // Operator read access is required in order to read the license
   // rule, err := op.srv.resolveToken(args.Token)
   // if err != nil {
   //    return err
   // }
   
   // if rule != nil && !rule.OperatorRead() {
   //    return acl.ErrPermissionDenied
   // }
   
   return op.getStoredLicense(reply)
}