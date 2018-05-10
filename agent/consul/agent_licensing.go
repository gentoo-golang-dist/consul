package consul

import (
   "context"
   "fmt"
   "math"
   "time"
   
   "github.com/hashicorp/consul/agent/license"
   "github.com/hashicorp/consul/agent/structs"
   "github.com/hashicorp/consul/lib"
   "github.com/hashicorp/go-memdb"
)

const (
   scaleThreshold = 64
)

func licenseMap(lic *license.License) map[string]string {
   m := make(map[string]string)
   if lic != nil {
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
      
      for _, f := range lic.Features.List() {
         if !first {
            features += ", "
         } else {
            first = false
         }
         features += f.String()
      }
      m["features"] = features
   }
    
   return m
}

func featureCheck(mgr *license.LicenseManager, feature license.Features, allowPrevious, emitLog bool) error {
   if mgr == nil {
      // everything is licensed for the first few seconds
      return nil
   } else {
      return mgr.FeatureCheck(feature, allowPrevious, emitLog)      
   }
}


func (s *Server) licenseCheck() {
   for {
      select {
      case <-time.After(time.Minute * 5):
         if len(s.config.Segments) > 0 {
            s.licenseManager.FeatureCheck(license.FeatureNetworkSegments, true, true)
         }
         
         _, areas,_ := s.fsm.State().AreaList(nil)
         if areas != nil && len(areas) > 0 {
            s.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, true, true)
         }
         
      case <-s.shutdownCh:
         return  
      }
   }
}

func (s *Server) waitForLicenseUpdate(lastSigned string) (bool, *structs.StoredLicense, error) {
   state := s.fsm.State()
   ws := memdb.NewWatchSet()
   ws.Add(s.shutdownCh)
   ws.Add(state.AbandonCh())
   _, lic, err := state.License(ws)
   if err != nil {
      return false, nil, err
   }
   
   // This handles loading a license from the FSM after 
   // a restart of Consul
   if lic != nil && lic.Signed != lastSigned {
      return true, lic, nil 
   }
   
   ws.Watch(nil)
   
   _, lic2, err := state.License(ws)
   if lic != nil && lic2 != nil && lic2.Signed != lic.Signed {
      return true, lic2, err
   } else {
      return false, nil, err
   }   
}

func (s *Server) licenseMonitor() {
   var lastLic string = ""
   for {
      update, lic, err := s.waitForLicenseUpdate(lastLic)
      if err != nil {
         s.logger.Printf("[WARN] consul: License syncing error (will retry): %v", err)
         select {
         case <-s.shutdownCh:
            return
         }
      } else if update {
         _, err := s.licenseManager.SetLicense(lic.Signed)
         if err != nil {
            s.logger.Printf("[ERR] license: failed to set the license: %v", err)
         } else {
            lastLic = lic.Signed
         }
      }
   }
}

func (s *Server) setupLicensing() error {
   licenseConfig := license.LicensingConfig{
      ExpirationCheckInterval: time.Second * 30, 
      Ctx: context.WithValue(context.Background(), "srv", s),
      InvalidateFn: func(ctx context.Context, current *license.License, signedBlob string) error {
         if srv, ok := ctx.Value("srv").(*Server); ok {
            _, lic, err := srv.fsm.State().License(nil)
            if err != nil {
               return err
            }
            
            if lic.Signed != signedBlob {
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
            _, licState, err := srv.fsm.State().License(nil)
            if err != nil {
               return err
            }
            
            // have to check just set license against the fsm state to make sure
            // we dont endlessly loop doing raftApply
            if licState == nil || signedBlob != licState.Signed {
               // update to raftApply and then send serf user events
               newLicense := structs.StoredLicense{Valid: true, Signed: signedBlob}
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
      go s.licenseMonitor()
      go s.licenseCheck()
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

func (s *Server) FeatureCheck(feature license.Features, allowPrevious, emitLog bool) error {
   return featureCheck(s.licenseManager, feature, allowPrevious, emitLog)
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
      c.licenseUpdateCh = make(chan bool, 1)
   }
   return err
}

func (c *Client) startLicensing() {
   go c.licenseManager.Start(c.shutdownCh)
   go c.licenseMonitor()
   go c.licenseCheck()
   // prime the chan so it will go ahead and poll fairly soon for the initial license
   c.licenseUpdateCh <- true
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

func (c *Client) pollLicense(lastSigned string) string {
   var args = structs.LicenseGetRequest{Datacenter: c.config.Datacenter}
   var rpcReply structs.StoredLicense
   
   if err := c.RPC("Operator.LicenseGetSigned", &args, &rpcReply); err != nil {
      c.logger.Printf("[ERR] license: Failed to retrieve the current license: %v", err)
      return lastSigned
   }
   
   if rpcReply.Signed != "" && rpcReply.Signed != lastSigned {
      _, err := c.licenseManager.SetLicense(rpcReply.Signed)
      if err != nil {
         c.logger.Printf("[ERR] license: Failed to set the current license: %v", err)
         return lastSigned
      }
      return rpcReply.Signed
   }
   return lastSigned
}

func (c *Client) scaleFactorPoll() int {
   // scaleFactorPoll increase the scale multiplier by 1 for each doubling of the number
   // of nodes after we reach the scaleThreshold. It increase more slowly than
   // scaleFactorImmediate and is suitable for infrequent polling operations where
   // the base duration is going to be longer to begin with.
   nodes := len(c.LANMembers())
   if nodes <= scaleThreshold {
      return 1
   }
   
   return int(math.Ceil(math.Log2(float64(nodes))-math.Log2(float64(scaleThreshold))) + 1.0)
}

func (c *Client) scaleFactorImmediate() int {
   // scaleFactorImmediate starts pretty small but increase faster than scaleFactorPoll
   // It should be used when we know we have updates and just want to make sure we dont
   // overload things
   nodes := len(c.LANMembers())
   if nodes <= scaleThreshold {
      return 1
   }
   
   return int(math.Ceil(float64(nodes) / float64(scaleThreshold)))
}

func (c *Client) calcScaledInterval(base, max time.Duration, scale int) time.Duration {
   dur := lib.RandomStagger(base * time.Duration(scale))
   if dur > max {
      return max
   }
   return dur
}

func (c *Client) licenseMonitor() {
   lastSigned := ""
   // goal each node should check at least every few hours for updates
   for {
      select {
      case <-time.After(c.calcScaledInterval(time.Hour, time.Hour * 12, c.scaleFactorPoll())):
         lastSigned = c.pollLicense(lastSigned)
      case <-c.licenseUpdateCh:
         
         select {
         // TODO: base of 15 minutes seems excessive
         case <-time.After(c.calcScaledInterval(time.Minute, time.Minute * 20, c.scaleFactorImmediate())):
            lastSigned = c.pollLicense(lastSigned)
         case <-c.shutdownCh:
            return
         }
      case <-c.shutdownCh:
         return
      }
   }
}

func (c *Client) FeatureCheck(feature license.Features, allowPrevious, emitLog bool) error {
   return featureCheck(c.licenseManager, feature, allowPrevious, emitLog)
}

func (c *Client) licenseCheck() {
   for {
      select {
      case <-time.After(time.Minute):
         if c.config.Segment != "" {
            c.licenseManager.FeatureCheck(license.FeatureNetworkSegments, true, true)
         }
      case <-c.shutdownCh:
         return  
      }
   }
}