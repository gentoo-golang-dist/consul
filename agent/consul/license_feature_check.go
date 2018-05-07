package consul

import (
   "fmt"
   "github.com/hashicorp/consul/agent/license"
)

func (s *Server) FeatureCheck(feature license.Features) error {
   if s.licenseManager == nil {
      return nil
   } else if s.licenseManager.HasFeature(feature) {
      return nil
   } else {
      return fmt.Errorf("Feature: %s is not licensed", feature.String())
   }
}

func (c *Client) FeatureCheck(feature license.Features) error {
   return fmt.Errorf("FeatureCheck not implemented for Client")
   // return c.LicenseManager.FeatureCheck(feature)
}

