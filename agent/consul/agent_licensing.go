package consul

import (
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
         default:
         }
      }
      
      if update {
         _, err := s.licenseManager.SetLicense(lic.Signed)
         if err != nil {
            s.logger.Printf("[ERR] license: failed to set the license: %v", err)
         } else {
            lastLic = lic.Signed
         }
      }
   }
}

func (s *Server) invalidateLicense(current *license.License, signedBlob string) error {
   _, lic, err := s.fsm.State().License(nil)
   if err != nil {
      return err
   }

   if lic == nil || lic.Signed != signedBlob {
      // the particular license is no longer in the store
      return nil
   }

   lic.Valid = false
   newReq := structs.LicenseSetRequest{License: lic, CAS: true}
   _, err = s.raftApply(structs.LicenseRequestType, newReq)
   return err
}

func (s *Server) propagateLicense(lic *license.License, signedBlob string) error {
   _, licState, err := s.fsm.State().License(nil)
   if err != nil {
      return err
   }
   
   // have to check just set license against the fsm state to make sure
   // we dont endlessly loop doing raftApply
   if licState == nil || signedBlob != licState.Signed {
      // update to raftApply and then send serf user events
      newLicense := structs.StoredLicense{Valid: true, Signed: signedBlob}
      newReq := structs.LicenseSetRequest{License: &newLicense, CAS: false}
      _, err := s.raftApply(structs.LicenseRequestType, newReq)
      if err != nil {
         return err
      }
      for name, segment := range s.LANSegments() {
         // serf event failure should not prevent the license manager from getting the new license
         // it was applied to raft and just the user event failed. The other clients/servers should
         // pick up the new license the next time they poll
         if err := segment.UserEvent(license.LicenseUpdateEvent, []byte{}, false); err != nil {
            s.logger.Printf("[WARN] license: failed to broadcast new license event on segment %q: %v", name, err)
         }
      }
   }
   return nil
}

func (s *Server) setupLicensing() error {
   licenseConfig := license.LicensingConfig{
      ExpirationCheckInterval: time.Second * 30, 
      InvalidateFn: s.invalidateLicense,
      PropagateFn: s.propagateLicense,
   }
   
   mgr, err := license.NewLicenseManager(s.logger, &licenseConfig)
   if err == nil {
      s.licenseManager = mgr
      go s.licenseManager.Start(s.shutdownCh)
      go s.licenseMonitor()
      go s.licenseCheck()
   }
   return err
}

func (s *Server) License() (*license.License, error) {
   if s.licenseManager == nil {
      return nil, fmt.Errorf("The license manager is not yet initialized")
   }
   return s.licenseManager.License()
}

func (s *Server) FeatureCheck(feature license.Features, allowPrevious, emitLog bool) error {
   return featureCheck(s.licenseManager, feature, allowPrevious, emitLog)
}

func (c *Client) setupLicensing() error {
   licenseConfig := license.LicensingConfig{
      ExpirationCheckInterval: time.Second * 30,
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

func (c *Client) License() (*license.License, error) {
   if c.licenseManager == nil {
      return nil, fmt.Errorf("The license manager is not yet initialized")
   }
   return c.licenseManager.License()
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

func (c *Client) calcScaledInterval(base, max time.Duration) time.Duration {
   nodes := len(c.LANMembers())
   scale := 1
   if nodes > scaleThreshold {
      scale = int(math.Ceil(float64(nodes) / float64(scaleThreshold)))
   }
   
   dur := lib.RandomStagger(base * time.Duration(scale))
   if dur > max {
      return max
   }
   return dur
}

func (c *Client) calcPollTime(min, max time.Duration) time.Duration {
   pollTime := min + lib.RandomStagger(max - min)
   
   // check if our license is going to expire before the random poll time
   // if so then we need to be a little more aggressive with the polling
   if lic, _ := c.License(); lic != nil {
      untilExp := time.Until(lic.ExpirationTime)
      if untilExp < pollTime {
         return lib.RandomStagger(untilExp)
      }
   }
   
   return pollTime
}

func (c *Client) licenseMonitor() {
   lastSigned := ""
   for {
      select {
      // 6-24h jitter unless the license would expire before that
      // in that case we get a little more aggressive and choose a 
      // random interval between 0 - <license expiration>
      case <-time.After(c.calcPollTime(6 * time.Hour, 24 * time.Hour)):
         lastSigned = c.pollLicense(lastSigned)
      case <-c.licenseUpdateCh:
         select {
         // 0-1m jitter up until we have more nodes than scaleThreshold (64)
         //
         // linear increase from 1 min to 20 min on the interval the delay is randomly selected from between 
         // 64 nodes and 1280 nodes, 20 mins for all larger clusters.
         //
         // Up until 1280 nodes this will average around 1 RPC per second in response to a license update
         // broadcast. It will be much lower in a normal steady state. Beyond 1280 nodes each doubling of
         // the nodes will double the number of RPCs per second.
         //
         // For a 5k node cluster this will still try to propagate the license within 20 minutes which
         // should average a little over 4 RPCs per second.
         //
         // 20 minutes was chosen as a max time because our temporary licenses last 30 minutes and the
         // goal was to ensure that the license propagated everywhere before the license could expire 
         case <-time.After(c.calcScaledInterval(time.Minute, time.Minute * 20)):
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