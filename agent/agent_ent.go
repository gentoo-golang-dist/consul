// +build consulent

package agent

import "github.com/hashicorp/consul/agent/consul"

func (a *Agent) initEnterprise(consulCfg *consul.Config) {
	// Setup the callback to use if the agent needs to be shutdown
	consulCfg.Shutdown = func() {
		if a.config.LeaveOnTerm {
			a.Leave()
		}
		a.ShutdownAgent()
	}
}
