// +build consulent

package agent

import (
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
)

// fixme(kit): stub to fix the enterprise build before we merge in auditing
type enterpriseAgent struct{}

// fillAgentServiceEnterpriseMeta adds the Namespace to the API response
func fillAgentServiceEnterpriseMeta(as *api.AgentService, entMeta *structs.EnterpriseMeta) {
	as.Namespace = entMeta.NamespaceOrDefault()
}

// fillHealtchCheckEnterpriseMeta adds the Namespace to the API response
func fillHealthCheckEnterpriseMeta(hc *api.HealthCheck, entMeta *structs.EnterpriseMeta) {
	hc.Namespace = entMeta.NamespaceOrDefault()
}

func (a *Agent) initEnterprise(consulCfg *consul.Config) error {
	// Setup the callback to use if the agent needs to be shutdown
	consulCfg.Shutdown = func() {
		if a.config.LeaveOnTerm {
			a.Leave()
		}
		a.ShutdownAgent()
	}
	return nil
}

// reloadEnterprise is a noop stub for the func defined agent_ent.go
func (a *Agent) reloadEnterprise(conf *config.RuntimeConfig) error {
	return nil
}

func (a *Agent) loadEnterpriseTokens(conf *config.RuntimeConfig) {
	a.tokens.UpdateServiceProviderTokens(conf.ACLServiceProviderTokens)
}
