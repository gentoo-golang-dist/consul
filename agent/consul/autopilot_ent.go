// +build ent

package consul

import "github.com/hashicorp/consul/agent/consul/autopilot"

func (s *Server) initAutopilot(config *Config) {
	apDelegate := &AdvancedAutopilotDelegate{
		AutopilotDelegate: AutopilotDelegate{server: s},
		promoter:          autopilot.NewAdvancedPromoter(s.logger, s.raft, s.serfLAN, s.getNodeMeta),
	}
	s.autopilot = autopilot.NewAutopilot(s.logger, apDelegate, config.AutopilotInterval, config.ServerHealthInterval)
}
