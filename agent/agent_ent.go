// +build consulent

package agent

import (
	"sync/atomic"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/eventlogger"
)

type enterpriseAgent struct {
	// eventer provides a backend for handling event logging. APIs are provided on the agent for interacting with
	// this reloadable type
	eventer atomic.Value
}

// fillAgentServiceEnterpriseMeta adds the Namespace to the API response
func fillAgentServiceEnterpriseMeta(as *api.AgentService, entMeta *structs.EnterpriseMeta) {
	as.Namespace = entMeta.NamespaceOrDefault()
}

// fillHealtchCheckEnterpriseMeta adds the Namespace to the API response
func fillHealthCheckEnterpriseMeta(hc *api.HealthCheck, entMeta *structs.EnterpriseMeta) {
	hc.Namespace = entMeta.NamespaceOrDefault()
}

// initEnterprise initializes enterprise specific agent functionality
func (a *Agent) initEnterprise(consulCfg *consul.Config) error {
	// Setup the eventer
	eCfg := event.Config{
		Log: a.logger,
		AuditConfig: event.AuditConfig{
			Log:     a.logger,
			Enabled: a.config.EnterpriseRuntimeConfig.AuditEnabled,
			Sinks:   a.config.EnterpriseRuntimeConfig.AuditSinks,
		},
	}
	a.eventer = atomic.Value{}
	eventer, err := event.NewEventer(eCfg)
	if err != nil {
		return err
	}
	a.eventer.Store(eventer)

	// Setup the callback to use if the agent needs to be shutdown
	consulCfg.Shutdown = func() {
		if a.config.LeaveOnTerm {
			a.Leave()
		}
		a.ShutdownAgent()
	}
	return nil
}

func (a *Agent) reloadEnterprise(conf *config.RuntimeConfig) error {
	// Reload Eventer
	// Build a new eventer
	eConf := event.Config{
		Log: a.logger,
		AuditConfig: event.AuditConfig{
			Log:     a.logger,
			Enabled: conf.EnterpriseRuntimeConfig.AuditEnabled,
			Sinks:   conf.EnterpriseRuntimeConfig.AuditSinks,
		},
	}
	newEventer, err := event.NewEventer(eConf)
	if err != nil {
		return err
	}
	// Atomically swap the old eventer out for the new one
	a.eventer.Store(newEventer)
	return nil
}

// loadEnterpriseTokens will load all static enterprise specific tokens
// into the token store
func (a *Agent) loadEnterpriseTokens(conf *config.RuntimeConfig) {
	a.tokens.UpdateServiceProviderTokens(conf.ACLServiceProviderTokens)
}

// enterpriseConsulConfig sets up the Consul configuration with enterprise
// config values from the runtime config
func (a *Agent) enterpriseConsulConfig(base *consul.Config) (*consul.Config, error) {
	base.ACLMSPDisableBootstrap = a.config.ACLMSPDisableBootstrap
	return base, nil
}

// WriteEvent atomically accesses the eventer from the agent, hands off the event payload, and syslogs the result.
func (a *Agent) WriteEvent(eventType string, payload interface{}) {
	// Atomically access our eventer, which may be reloaded during runtime
	e := a.eventer.Load().(*event.Eventer)
	et := eventlogger.EventType(eventType)

	// Write out our payload to the configured sinks
	_ = e.Write(et, payload)
}
