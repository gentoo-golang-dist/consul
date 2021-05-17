// +build consulent

package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib"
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
	lic, err := licensemanager.LoadLicense(a.config.LicensePath)
	if err != nil {
		return fmt.Errorf("error loading license: %w", err)
	}

	if lic != "" {
		return a.configureAndRunLicensing(lic)
	}

	if licensemanager.BuiltinLicense {
		return a.configureAndRunLicensing("")
	} else if a.config.ServerMode {
		// TODO (licensing) figure out the right error message to log including relevant URLs
		return fmt.Errorf("server agents require a license to be loaded via the configuration")
	} else if a.tokens.AgentToken() == "" {
		return fmt.Errorf("client agents require an ACL token to be able to automatically retrieve the license")
	} else if len(a.config.StartJoinAddrsLAN) == 0 && len(a.config.RetryJoinLAN) == 0 {
		return fmt.Errorf("client agents require start_join or retry_join configuration to be able to automatically retrieve the license from the servers")
	}

	return a.initializeLicenseFromServers(ctx)
}

// initializeLicenseFrom
func (a *Agent) initializeLicenseFromServers(ctx context.Context) error {
	// we want to limit how long we can hang around unlicensed to 5m
	timedCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	lic, err := a.baseDeps.AutoConfig.RetrieveLicense(timedCtx)
	if err != nil {
		return fmt.Errorf("Unable to retrieve license from the servers: %w", err)
	}

	if lic != "" {
		a.logger.Info("successfully retrieved a license from the Consul Enterprise servers")
	}

	err = a.configureAndRunLicensing(lic)
	if err != nil {
		return err
	}

	err = a.baseDeps.AutoConfig.StartLicenseMonitor(&lib.StopChannelContext{StopCh: a.shutdownCh}, func() int {
		if a.delegate != nil {
			return len(a.LANMembers())
		}
		// while this is probably very inaccurate we should not really ever
		// hit this case. If we do it is because we failed to create the
		// delegate until the license monitor receives an event notification
		// that the license was updated. In theory that should be impossible
		// as that would indicate that we have already setup serf and therefore
		// the delegate should be set too. There is a small race condition after
		// the delegate sets up serf and when it gets set on the Agent. So this
		// special case is for when we lose that race. We don't return 0 because
		// it could mess with the AutoConfig calculation of scaled polling intervals
		return 1
	})
	if err != nil {
		return fmt.Errorf("error starting license monitor: %w", err)
	}

	return nil
}

func (a *Agent) configureAndRunLicensing(lic string) error {
	parsedLicense, err := a.baseDeps.LicenseManager.Configure(lic, a.LicenseError, a.LicenseUpdate)
	if err != nil {
		return fmt.Errorf("error initializing license: %w", err)
	}
	a.logger.Info("initialized license", "id", parsedLicense.LicenseID, "expiration", parsedLicense.ExpirationTime.String(), "features", strings.Join(parsedLicense.Features.StringList(), ", "))

	// These go routines need to be bound to the lifetime of the Agent. The context passed into this
	// function has a lifetime bound to the startup operation to allow the cmd package to cancel startup.
	// Therefore we create the new context bound to the shutdownCh of the Agent itself to pass off
	// to the go routines.
	agentCtx := &lib.StopChannelContext{StopCh: a.shutdownCh}
	go a.baseDeps.LicenseManager.Run(agentCtx)
	go a.licenseCheck(agentCtx)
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

// licenseCheck will execute a routine to periodically check
// whether in use features are licensed. In particular features
// such as network segments, and network areas that just run
// behind the scenes but otherwise would perform no license
// checks need to have this periodic check performed to ensure
// the proper warning log messages get emitted. These features
// are also too embedded into basic clustering functionality
// to allow them to be disabled by a change in licensing without
// very bad consequences for users so this really is nothing
// more than a way to get their usage logged.
func (a *Agent) licenseCheck(ctx context.Context) {
	for {
		select {
		case <-time.After(time.Minute):
			if a.delegate != nil {
				a.delegate.LicenseCheck()
			}
		case <-ctx.Done():
			return
		}
	}
}
