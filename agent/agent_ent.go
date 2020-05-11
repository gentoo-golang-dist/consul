// +build consulent

package agent

import (
	"sync"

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
	eventer     *event.Eventer
	eventerLock sync.RWMutex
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
	eventer, err := event.NewEventer(eCfg)
	if err != nil {
		return err
	}
	a.eventer = eventer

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

	// Swap the eventer
	a.eventerLock.Lock()
	a.eventer = newEventer
	a.eventerLock.Unlock()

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

// WriteEvent hands off the event payload to the eventer.
func (a *Agent) WriteEvent(eventType string, payload interface{}) {
	et := eventlogger.EventType(eventType)

	// Write out our payload to the configured sinks. We wrap this in a RLock to ensure that we don't write events
	// while the eventer is being written to in a reload
	a.eventerLock.RLock()
	_ = a.eventer.Write(et, payload)
	a.eventerLock.RUnlock()
}
