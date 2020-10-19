package autopilotent

import (
	"fmt"

	"github.com/hashicorp/go-hclog"
	autopilot "github.com/hashicorp/raft-autopilot"
)

// getConfigExt is a helper for pulling the PromoterConfig out of the Ext field
// of the autopilot Config. It may return nil if it was unabled to get the
// configuration.
func getConfigExt(logger hclog.Logger, conf *autopilot.Config) *Config {
	if conf.Ext == nil {
		return nil
	}
	ext, ok := conf.Ext.(*Config)
	if !ok {
		logger.Error("autopilot config extension is the wrong type",
			"required", fmt.Sprintf("%T", (*Config)(nil)),
			"actual", fmt.Sprintf("%T", conf.Ext))
		return nil
	}
	return ext
}

// getServerExit is a helper for pulling the PromoterServer out of the Ext field
// of the autopilot Server. It may return nil if it was unabled to get the
// extension.
func getServerExt(logger hclog.Logger, srv *autopilot.Server) *Server {
	if srv.Ext == nil {
		return nil
	}
	ext, ok := srv.Ext.(*Server)
	if !ok {
		logger.Error("autopilot server extension is the wrong type",
			"required", fmt.Sprintf("%T", (*Server)(nil)),
			"actual", fmt.Sprintf("%T", srv.Ext))
		return nil
	}
	return ext
}

// getStateExit is a helper for pulling the PromoterState out of the Ext field
// of the autopilot State. It may return nil if it was unabled to get the
// state.
func getStateExt(logger hclog.Logger, state *autopilot.State) *State {
	if state.Ext == nil {
		return nil
	}
	ext, ok := state.Ext.(*State)
	if !ok {
		logger.Error("autopilot state extension is the wrong type",
			"required", fmt.Sprintf("%T", (*Server)(nil)),
			"actual", fmt.Sprintf("%T", state.Ext))
		return nil
	}
	return ext
}
