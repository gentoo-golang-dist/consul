// +build consulent

package consul

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/licensemanager"
)

func (s *Server) FeatureCheck(feature license.Features, allowPrevious, emitLog bool) error {
	if s.licenseManager == nil {
		// everything is licensed for the first few seconds
		return nil
	}

	return s.licenseManager.FeatureCheck(feature, allowPrevious, emitLog)
}

func (s *Server) License() (*license.License, error) {
	if s.licenseManager == nil {
		return nil, fmt.Errorf("The license manager is not yet initialized")
	}

	return s.licenseManager.License()
}

func (s *Server) initLicensing() error {
	licenseConfig := licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		IsServer:                true,
		ErrorFn:                 s.licenseError,
		InitialLicense:          s.config.License,
		PropagateFn:             s.propagateLicense,
	}

	mgr, err := licensemanager.NewLicenseManager(s.logger, &licenseConfig)
	s.licenseManager = mgr

	// Ideally this would go into startLicensing (sounds like the logical place) but we may
	// need the manager to respond to License requests earlier before the rest of enterprise
	// and licensing features are available.
	go s.licenseManager.Start(s.shutdownCh)

	return err
}

func (s *Server) startLicensing() error {
	go s.licenseCheck()
	return nil
}

func (s *Server) licenseStats() map[string]string {
	if lic, err := s.License(); err == nil && lic != nil {
		return lic.ToMap()
	}
	return nil
}

type serverShutdownCtx struct {
	srv *Server
}

func (ctx *serverShutdownCtx) Deadline() (deadline time.Time, ok bool) {
	// zero value of time.Time and ok are what we want here
	return
}

func (ctx *serverShutdownCtx) Done() <-chan struct{} {
	return ctx.srv.shutdownCh
}

func (ctx *serverShutdownCtx) Err() error {
	select {
	case <-ctx.srv.shutdownCh:
		return context.Canceled
	default:
		return nil
	}
}

func (ctx *serverShutdownCtx) Value(key interface{}) interface{} {
	return nil
}

func (s *Server) licenseCheck() {
	for {
		select {
		case <-time.After(time.Minute * 5):
			if len(s.config.Segments) > 0 {
				s.licenseManager.FeatureCheck(license.FeatureNetworkSegments, true, true)
			}

			_, areas, _ := s.fsm.State().AreaList(nil)
			if areas != nil && len(areas) > 0 {
				s.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, true, true)
			}

		case <-s.shutdownCh:
			return
		}
	}
}

func (s *Server) licenseError(current *license.License, signedBlob string) {
	if s.config.Shutdown != nil {
		s.config.Shutdown()
	}
	s.Shutdown()
}

func (s *Server) notifyLicenseUpdate() {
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

func (s *Server) propagateLicense(lic *license.License, signedBlob string) error {
	s.notifyLicenseUpdate()
	return nil
}
