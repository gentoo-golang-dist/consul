// +build consulent

package consul

import (
	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/licensemanager"
)

func (s *Server) LicenseCheck() {
	if len(s.config.Segments) > 0 {
		s.licenseManager.FeatureCheck(license.FeatureNetworkSegments, true, true)
	}

	_, areas, _ := s.fsm.State().AreaList(nil)
	if areas != nil && len(areas) > 0 {
		s.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, true, true)
	}
}

func (s *Server) NotifyLicenseUpdate() {
	for name, segment := range s.LANSegments() {
		if segment == nil {
			// this WILL be the case when we are setting the initial license as we
			// will not have initialized serf yet
			continue
		}
		// serf event failure should not prevent the license manager from getting the new license
		// it was applied to raft and just the user event failed. The other clients/servers should
		// pick up the new license the next time they poll
		if err := segment.UserEvent(licensemanager.LicenseUpdateEvent, []byte{}, false); err != nil {
			s.logger.Warn("failed to broadcast new license event on segment",
				"segment", name,
				"error", err,
			)
		}
	}
}
