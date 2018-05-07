package consul

import (
   "context"
   "fmt"
   "time"
   
   "github.com/hashicorp/consul/agent/license"
   "github.com/hashicorp/consul/agent/structs"
)

func licenseMap(lic *license.License) map[string]string {
   m := make(map[string]string)
   m["id"] = lic.LicenseID
   m["customer"] = lic.CustomerID
   m["install_id"] = lic.InstallationID
   m["issue_time"] = lic.IssueTime.String()
   m["start_time"] = lic.StartTime.String()
   m["expiration_time"] = lic.ExpirationTime.String()
   m["product"] = lic.Product
   if pkg, ok := lic.Flags["package"].(string); ok {
      m["package"] = pkg   
   }
   features := ""
   first := true
   
   for _, f := range lic.Features().List() {
      if !first {
         features += ", "
      } else {
         first = false
      }
      features += f.String()
   }
   m["features"] = features
    
   return m
}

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
            if err != nil {
               return err
            }
            for name, segment := range srv.LANSegments() {
               // serf event failure should not prevent the license manager from getting the new license
               // it was applied to raft and just the user event failed. The other clients/servers should
               // pick up the new license the next time they poll
               if err := segment.UserEvent(license.LicenseUpdateEvent, []byte{}, false); err != nil {
                  srv.logger.Printf("[WARN] license: failed to broadcast new license event on segment %q: %v", name, err)
               }
            }
            return nil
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

func (s *Server) LicenseStats() (map[string]string, error) {
   if s.licenseManager == nil {
      return nil, fmt.Errorf("The license manager is not yet initialized")
   }
   lic, err := s.licenseManager.License()
   if err != nil {
      return nil, err
   }
   
   return licenseMap(lic), nil
}

func (c *Client) setupLicensing() error {
   licenseConfig := license.LicensingConfig{
      ExpirationCheckInterval: time.Second * 30,
      Ctx: nil,
      InvalidateFn: nil,
      PropagateFn: nil,
   }
   
   mgr, err := license.NewLicenseManager(c.logger, &licenseConfig)
   if err == nil {
      c.licenseManager = mgr
      go c.licenseManager.Start(c.shutdownCh)
   }
   return err
}

func (c *Client) LicenseStats() (map[string]string, error) {
   if c.licenseManager == nil {
      return nil, fmt.Errorf("The license manager is not yet initialized")
   }
   lic, err := c.licenseManager.License()
   if err != nil {
      return nil, err
   }
   
   return licenseMap(lic), nil
}