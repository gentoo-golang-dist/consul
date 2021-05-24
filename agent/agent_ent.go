// +build consulent

package agent

import (
	"context"
	"fmt"
	"sync"

	"github.com/hashicorp/consul-licensing/license"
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

// enterpriseConsulConfig sets up the Consul configuration with enterprise
// config values from the runtime config
func enterpriseConsulConfig(cfg *consul.Config, runtimeCfg *config.RuntimeConfig) {
	cfg.ACLMSPDisableBootstrap = runtimeCfg.ACLMSPDisableBootstrap
	// TODO - for the time being we are going to ignore errors as we will move this more later
	cfg.License, _ = runtimeCfg.License()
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

// LicenseUpdate is the callback the license manager will use to notify us about an updated license
// We mostly just need to notify the server to send out a serf notification
func (a *Agent) LicenseUpdate(_ *license.License, _ string) {
	if a.delegate != nil {
		a.delegate.NotifyLicenseUpdate()
	}
}

// LicenseError is the callback the license manager will use to notify us about reaching the
// termination time of the currently configured license
func (a *Agent) LicenseError(err error) {
	a.logger.Error("shutting down due to licensing error", "error", err)
	a.ShutdownAgent()
}

// startLicenseManager will load the license, configure the manager and start its
// background go routines
func (a *Agent) startLicenseManager(ctx context.Context) error {
	lic, err := a.config.License()
	if err != nil {
		return fmt.Errorf("error loading license: %w", err)
	}

	if err := a.baseDeps.LicenseManager.Configure(lic, a.LicenseError, a.LicenseUpdate); err != nil {
		return fmt.Errorf("error initializing license: %w", err)
	}

	go a.baseDeps.LicenseManager.Run(ctx)

	return nil
}

// stopLicenseManager is used to stop the license management go routines
func (a *Agent) stopLicenseManager() {
	a.baseDeps.LicenseManager.Shutdown()
}

// enterpriseStats will output all the Consul Enterprise specific agent stats
func (a *Agent) enterpriseStats() map[string]map[string]string {
	var stats map[string]map[string]string

	var lstats map[string]string
	if lic, err := a.baseDeps.LicenseManager.License(); err == nil && lic != nil {
		lstats = lic.ToMap()
	}

	if lstats != nil {
		stats = make(map[string]map[string]string)

		stats["license"] = lstats
	}

	return stats
}
