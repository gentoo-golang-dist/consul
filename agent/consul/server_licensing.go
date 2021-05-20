// +build consulent

package consul

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-memdb"
	"golang.org/x/time/rate"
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
	go s.licenseMonitor()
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

func (s *Server) licenseMonitor() {
	limiter := rate.NewLimiter(rate.Limit(s.config.LicenseUpdateRate), s.config.LicenseUpdateBurst)
	var ctx context.Context = &serverShutdownCtx{srv: s}

	var lastLic string = ""
	for {
		if err := limiter.Wait(ctx); err != nil {
			return
		}

		update, lic, err := s.waitForLicenseUpdate(lastLic)
		if err != nil {
			s.logger.Warn("License syncing error (will retry)", "error", err)
			select {
			case <-s.shutdownCh:
				return
			default:
			}
		}

		if update {
			if lic == nil {
				_, err := s.licenseManager.ResetLicense()
				if err != nil {
					s.logger.Error("failed to reset the license", "error", err)
				} else {
					lastLic = ""
				}
			} else {
				_, err := s.licenseManager.SetLicense(lic.Signed)
				if err != nil {
					s.logger.Error("failed to set the license", "error", err)
				} else {
					lastLic = lic.Signed
				}
			}
		}
	}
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

	// We need to use the new state here
	_, lic2, err := s.fsm.State().License(ws)
	if lic2 != nil && lic2.Signed != lastSigned {
		return true, lic2, err
	} else if lic2 == nil && lic != nil {
		return true, nil, err
	} else {
		return false, nil, err
	}
}

func (s *Server) licenseError(current *license.License, signedBlob string) {
	if s.raft != nil && signedBlob != "" {
		_, lic, err := s.fsm.State().License(nil)
		if err == nil && lic != nil && lic.Signed != signedBlob {
			lic.Valid = false
			newReq := structs.LicenseSetRequest{License: lic, CAS: true}
			s.raftApply(structs.LicenseRequestType, newReq)
		}
	}

	if s.config.Shutdown != nil {
		s.config.Shutdown()
	}
	s.Shutdown()
}

func (s *Server) notifyLicenseUpdate() {
	for name, segment := range s.LANSegments() {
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
	if s.raft == nil && s.serfLAN == nil {
		return nil
	}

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
		s.notifyLicenseUpdate()
	}
	return nil
}
