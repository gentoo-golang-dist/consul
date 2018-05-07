package consul

import (
   "context"
   "fmt"
   "time"
   
   "github.com/hashicorp/consul/agent/license"
   "github.com/hashicorp/consul/agent/structs"
)

// setupLicensing is used to setup the LicenseManager
func (s *Server) setupLicensing() error {
   licenseConfig := license.LicensingConfig{
      ExpirationCheckInterval: time.Second * 30, 
      Ctx: context.WithValue(context.Background(), "srv", s),
      InvalidateFn: func(ctx context.Context, current *license.License, signedBlob string) error {
         if srv, ok := ctx.Value("srv").(*Server); ok {
            // TODO replace with raftApply to update license to be invalid
            srv.logger.Printf("[TRACE] Invalidating License")
            _, lic, err := srv.fsm.State().License(nil)
            if err != nil {
               return err
            }
            
            if lic.License.LicenseID != current.LicenseID {
               srv.logger.Printf("[TRACE] Wont invalidate non-matching license: %s, %s\n", lic.License.LicenseID, current.LicenseID)
               // the particular license is no longer in the store
               return nil
            }
            
            lic.Valid = false
            newReq := structs.LicenseSetRequest{License: lic, CAS: true}
            _, err = srv.raftApply(structs.LicenseRequestType, newReq)
            return err
         } else {
            return fmt.Errorf("Failed to get Server from context")
         }
      },
      PropagateFn: func(ctx context.Context, lic *license.License, signedBlob string) error {
         if srv, ok := ctx.Value("srv").(*Server); ok {
            // update to raftApply and then send serf user events
            srv.logger.Printf("[TRACE] Propagate License: %s", lic.LicenseID)
            newLicense := structs.StoredLicense{Valid: true, License: lic, Signed: signedBlob}
            newReq := structs.LicenseSetRequest{License: &newLicense, CAS: false}
            _, err := srv.raftApply(structs.LicenseRequestType, newReq)
            return err
         } else {
            return fmt.Errorf("Failed to get Server from context")
         }
      }}
   
   mgr, err := license.NewLicenseManager(s.logger, &licenseConfig)
   if err == nil {
      s.licenseManager = mgr
      go s.licenseManager.Start(s.shutdownCh)
   }
   return err
}