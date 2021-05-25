// +build consulent

package consul

import (
	"github.com/hashicorp/consul-licensing/license"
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
	_, builtin := s.licenseManager.SignedLicense()
	if builtin {
		return
	}

	// Here we are attempting to determine the license ID. This SHOULD always
	// work without error but just in case we can ignore it. Sending the license
	// id in the notification is an optimization to reduce having all clients
	// poll for the license soon after a server is restarted regardless of
	// its license changing.
	var licenseID string
	lic, err := s.licenseManager.License()
	if err != nil {
		s.logger.Error("error getting license from manager", "error", err)
	}
	if lic != nil {
		licenseID = lic.LicenseID
	}

	// hash the license and send it along in the event so that the client can know

	for name, segment := range s.LANSegments() {
		if segment == nil {
			// this WILL be the case when we are setting the initial license as we
			// will not have initialized serf yet
			continue
		}
		// serf event failure should not prevent the license manager from getting the new license
		// it was applied to raft and just the user event failed. The other clients/servers should
		// pick up the new license the next time they poll
		if err := segment.UserEvent(licenseUpdateEvent, []byte(licenseID), false); err != nil {
			s.logger.Warn("failed to broadcast new license event on segment",
				"segment", name,
				"error", err,
			)
		}
	}
}
