//go:build consulent

package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/armon/go-metrics"
	"github.com/armon/go-metrics/prometheus"
	"github.com/hashicorp/eventlogger"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-uuid"

	"github.com/hashicorp/consul-licensing/license"

	"github.com/hashicorp/consul/acl"
	cachetype "github.com/hashicorp/consul/agent/cache-types"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/proxycfg"
	proxycfgglue "github.com/hashicorp/consul/agent/proxycfg-glue"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/lib/file"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/version"
)

const (
	licenseSyncRoutineName    = "license-sync"
	licenseManagerRoutineName = "license-manager"
	licenseMonitorRoutineName = "license-monitor"
	auditConfigFile           = "audit-config-salt.info"

	licenseErrCommon = `To add a license, configure "license_path" in your configuration file, use the CONSUL_LICENSE environment variable, or use the CONSUL_LICENSE_PATH environment variable. For a trial license of Consul Enterprise, visit https://consul.io/trial.`
)

var (
	serverLicenseRequiredErr       = fmt.Errorf("license is missing. %s", licenseErrCommon)
	clientMissingACLTokenErr       = fmt.Errorf("license is missing and cannot be automatically retrieved without an ACL token. %s", licenseErrCommon)
	clientMissingJoinAddrsErr      = fmt.Errorf("license is missing and cannot be automatically retrieved without specifying start_join or retry_join addresses of servers. %s", licenseErrCommon)
	clientNotConnectedToServersErr = fmt.Errorf("licensing is missing and the client is not connected to any servers. %s", licenseErrCommon)
)

func init() {
	// These Gauges are defined over in agent.go. It is easier to just append using this init func
	// than it would be to setup an enterprise only set of metric gauges and get them setup correctly.
	Gauges = append(Gauges,
		prometheus.GaugeDefinition{
			Name: []string{"system", "licenseExpiration"},
			Help: "Represents the number of hours until the current license is going to expire",
		},
	)
}

type enterpriseAgent struct {
	// eventer provides a backend for handling event logging. APIs are provided on the agent for interacting with
	// this reloadable type
	eventer     *event.Eventer
	eventerLock sync.RWMutex

	rpcClientPartitions pbpartition.PartitionServiceClient
}

// fillAgentServiceEnterpriseMeta adds the Namespace to the API response
func fillAgentServiceEnterpriseMeta(as *api.AgentService, entMeta *acl.EnterpriseMeta) {
	as.Namespace = entMeta.NamespaceOrDefault()
	as.Partition = entMeta.PartitionOrDefault()
}

// fillHealtchCheckEnterpriseMeta adds the Namespace to the API response
func fillHealthCheckEnterpriseMeta(hc *api.HealthCheck, entMeta *acl.EnterpriseMeta) {
	hc.Namespace = entMeta.NamespaceOrDefault()
	hc.Partition = entMeta.PartitionOrDefault()
}

func (a *Agent) registerEntCache() {
	a.cache.RegisterType(cachetype.ExportingPartitionsName, &cachetype.ExportingPartitions{RPC: a})
}

// initEnterprise initializes enterprise specific agent functionality
func (a *Agent) initEnterprise(consulCfg *consul.Config) error {
	// Setup the eventer
	eCfg := event.Config{
		Log: a.logger,
		AuditConfig: event.AuditConfig{
			Log:        a.logger,
			Enabled:    a.config.EnterpriseRuntimeConfig.AuditEnabled,
			Sinks:      a.config.EnterpriseRuntimeConfig.AuditSinks,
			RPCEnabled: a.config.EnterpriseRuntimeConfig.AuditRPCEnabled,
		},
	}

	if a.config.EnterpriseRuntimeConfig.AuditEnabled {
		salt, err := getOrGenerateAuditConfigSalt(a.config, a.logger)
		if err == nil {
			eCfg.AuditConfig.AuditSalt = salt
		} else {
			a.logger.Error("Failed to generate audit log salt value", "error", err)
			return err
		}
	}

	eventer, err := event.NewEventer(eCfg)
	if err != nil {
		return err
	}
	a.eventer = eventer

	// Initialize protobuf service client
	conn, err := a.baseDeps.GRPCConnPool.ClientConn(a.config.Datacenter)
	if err != nil {
		return err
	}
	a.rpcClientPartitions = pbpartition.NewPartitionServiceClient(conn)
	return nil
}

func (a *Agent) reloadEnterprise(conf *config.RuntimeConfig) error {
	// Reload Eventer
	// Build a new eventer
	eConf := event.Config{
		Log: a.logger,
		AuditConfig: event.AuditConfig{
			Log:        a.logger,
			Enabled:    conf.EnterpriseRuntimeConfig.AuditEnabled,
			Sinks:      conf.EnterpriseRuntimeConfig.AuditSinks,
			RPCEnabled: conf.EnterpriseRuntimeConfig.AuditRPCEnabled,
		},
	}
	if a.config.EnterpriseRuntimeConfig.AuditEnabled {
		salt, err := getOrGenerateAuditConfigSalt(a.config, a.logger)
		if err == nil {
			eConf.AuditConfig.AuditSalt = salt
		} else {
			a.logger.Error("Failed to generate audit log salt value", "error", err)
			return err
		}
	}
	newEventer, err := event.NewEventer(eConf)
	if err != nil {
		return err
	}

	// Swap the eventer
	a.eventerLock.Lock()
	a.eventer = newEventer
	a.eventerLock.Unlock()

	return a.reloadLicense(conf)
}

// enterpriseConsulConfig sets up the Consul configuration with enterprise
// config values from the runtime config
func enterpriseConsulConfig(cfg *consul.Config, runtimeCfg *config.RuntimeConfig) {
	cfg.ACLMSPDisableBootstrap = runtimeCfg.ACLMSPDisableBootstrap
	cfg.AgentPartition = runtimeCfg.Partition
	cfg.DisablePerTenancyUsageMetrics = runtimeCfg.Telemetry.DisablePerTenancyUsageMetrics
}

// validateFIPSConfig is a noop stub for the func defined in agent_ent.go
func validateFIPSConfig(c *config.RuntimeConfig) error {
	if version.GetFIPSInfo() == "" {
		return nil
	}
	if c.AutoConfig.Enabled == true {
		return nil
	} else {
		missingFields := make([]string, 0)
		if c.EncryptKey == "" {
			missingFields = append(missingFields, "encrypt")
		}
		if !c.TLS.HTTPS.VerifyIncoming || !c.TLS.InternalRPC.VerifyIncoming {
			missingFields = append(missingFields, "tls.defaults.verify_incoming")
		}
		if !c.TLS.HTTPS.VerifyOutgoing || !c.TLS.InternalRPC.VerifyOutgoing {
			missingFields = append(missingFields, "tls.defaults.verify_outgoing")
		}
		if !c.TLS.InternalRPC.VerifyServerHostname {
			missingFields = append(missingFields, "tls.internal_rpc.verify_server_hostname")
		}
		if !c.AutoEncryptAllowTLS {
			missingFields = append(missingFields, "auto_encrypt.allow_tls")
		}
		if len(missingFields) > 0 {
			return fmt.Errorf("need to set configuration fields for FIPS encrypted communication: %v", missingFields)
		}
		return nil
	}
}

// getOrGenerateAuditConfigSalt retrieves the audit log salt from the audit-config file
// or generates a new salt and stores it to audit-config file.
// It will not store anything if the datadir is not specified in the runtime config and will
// simply generate a salt
func getOrGenerateAuditConfigSalt(c *config.RuntimeConfig, log hclog.InterceptLogger) (string, error) {
	var salt string
	var err error

	if datadir := c.DataDir; datadir != "" {
		path := filepath.Join(datadir, auditConfigFile)

		if _, err = os.Stat(path); err == nil {
			b, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			salt = string(b)
		} else if errors.Is(err, os.ErrNotExist) {
			salt, err = uuid.GenerateUUID()
			if err != nil {
				return "", err
			}
			file.WriteAtomic(path, []byte(salt))
		} else {
			return "", err
		}
	} else {
		log.Debug("not persisting audit salt because there is no data directory")
		salt, err = uuid.GenerateUUID()
		if err != nil {
			return "", err
		}
	}

	return salt, nil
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

func (a *Agent) getAuditHash(s string) (string, error) {
	a.eventerLock.RLock()
	s, err := event.HMACIdentifiedValue(s, a.eventer.AuditConfig)
	a.eventerLock.RUnlock()
	return s, err
}

// TODO: enrich RPC logs with more info after stress testing
func (a *Agent) writeAuditRPCEvent(method string, stage string) interface{} {
	payload := event.AuditPayload{
		Version:   event.V1,
		Type:      event.RPCEvent,
		Timestamp: time.Now(),
		Stage:     event.Stage(stage),
	}

	payloadID, err := uuid.GenerateUUID()

	if err != nil {
		a.logger.Error("could not audit RPC event", "error", err, "request", payload)
		return nil
	}
	payload.ID = payloadID

	aReq := event.Request{Operation: method}
	payload.Request = &aReq

	a.WriteEvent(string(event.AuditEvent), payload)
	return payload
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

	if a.config.ServerMode {
		return serverLicenseRequiredErr
	} else if a.tokens.AgentToken() == "" {
		return clientMissingACLTokenErr
	} else if len(a.config.RetryJoinLAN) == 0 {
		return clientMissingJoinAddrsErr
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

	return a.startLicenseSync()
}

// startLicenseSync doesn't do much other than start the license syncing go routine with the correct
// arguments. Its kind of lengthy so it has its own func to avoid copy pasting this in a couple
// places.
func (a *Agent) startLicenseSync() error {
	agentCtx := &lib.StopChannelContext{StopCh: a.shutdownCh}
	err := a.routineManager.Start(agentCtx, licenseSyncRoutineName, func(ctx context.Context) error {
		return a.baseDeps.AutoConfig.RunLicenseSync(ctx, func() int {
			if a.delegate != nil {
				return len(a.LANMembersInAgentPartition())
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
	})
	if err != nil {
		return fmt.Errorf("error starting license monitor: %w", err)
	}
	return nil
}

// configureAndRunLicensing will configure the license manager with the provided initial license
// and then start the necessary go routines for the manager and background license monitoring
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
	if err := a.routineManager.Start(agentCtx, licenseManagerRoutineName, a.baseDeps.LicenseManager.Run); err != nil {
		return fmt.Errorf("error starting the license manager: %w", err)
	}
	if err := a.routineManager.Start(agentCtx, licenseMonitorRoutineName, a.licenseCheck); err != nil {
		return fmt.Errorf("error starting licensing monitor: %w", err)
	}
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
func (a *Agent) licenseCheck(ctx context.Context) error {
	// initialize the license expiration metric
	a.setLicenseExpirationMetric()

	for {
		select {
		case <-time.After(time.Minute):
			if a.delegate != nil {
				a.delegate.LicenseCheck()
			}

			a.setLicenseExpirationMetric()
		case <-ctx.Done():
			return nil
		}
	}
}

func (a *Agent) setLicenseExpirationMetric() {
	lic, err := a.baseDeps.LicenseManager.License()
	if err != nil {
		a.logger.Error("error getting license from the manager", "error", err)
	}
	if lic != nil {
		metrics.SetGauge([]string{"system", "licenseExpiration"}, float32(time.Until(lic.ExpirationTime).Hours()))
	}
}

// reloadLicense is responsible for updating the license in response to a configuration reload
func (a *Agent) reloadLicense(conf *config.RuntimeConfig) error {
	// Reload the license
	lic, err := licensemanager.LoadLicense(conf.LicensePath)
	if err != nil {
		return err
	}

	// Whether the new configurations license is okay and what we should do depend on the current licensing state. The table
	// below describes all the scenarios we care about including what operations should be performed in each case.
	// The code that follows the table is meant to just implement this behavior although the cases aren't handled in order.
	//
	// | #  | Server? | Current License Source | License From Config Reload | Operations to Perform                             |
	// +----+-----------------+---------+------------------------+----------------------------+---------------------------------------------------+
	// | 1 | server  | config                 | no                         | error                                             |
	// | 2 | server  | config                 | yes                        | set license                                       |
	// | 3 | client  | config                 | no                         | attempt license retrieval and start sync          |
	// | 4 | client  | config                 | yes                        | set license                                       |
	// | 5 | client  | auto-retrieval         | no                         | nothing                                           |
	// | 6 | client  | auto-retrieval         | yes                        | set license and stop license sync                 |
	//

	// This handles cases 2, 4 and 6 from the table
	// For several of those the license sync routine will not be running.
	// Issuing the stop won't hurt anything though.
	if lic != "" {
		_, err = a.baseDeps.LicenseManager.SetLicense(lic)
		if err != nil {
			return err
		}
		a.routineManager.Stop(licenseSyncRoutineName)
		return nil
	}

	// This handles case 5. if no license is in the config
	// and the license sync routine is running then nothing needs
	// to be done.
	if a.routineManager.IsRunning(licenseSyncRoutineName) {
		return nil
	}

	// This handles case 1 where this is a server and the license was
	// removed from the env. In this case we need to error out.
	if a.config.ServerMode {
		return serverLicenseRequiredErr
	}

	// At this point all other cases have been exhausted so from here on we are handling case
	// 3. This is a client agent that previously had its license defined via configuration but
	// that was since removed.

	// We need to do the basic check to see if the agent is configured with a token. If it
	// isn't then we know server retrieval of the license is going to fail and can error
	// early.
	if a.tokens.AgentToken() == "" {
		return clientMissingACLTokenErr
	}

	if a.baseDeps.Router.FindLANServer() == nil {
		return clientNotConnectedToServersErr
	}

	// we are going to attempt to retrieve the license from the servers now but don't want to hang
	// around in the reloading state that long. 5s is chosen pretty arbitrarily. However, it must be
	// short, because during this period we will not be allowing agent anti-entropy syncing from working,
	// and we will be holding the state lock. So pretty much nothing happens regarding agent registrations
	// etc. until this finishes. The
	timedCtx, cancel := context.WithTimeout(&lib.StopChannelContext{StopCh: a.shutdownCh}, 5*time.Second)
	defer cancel()
	lic, err = a.baseDeps.AutoConfig.RetrieveLicense(timedCtx)
	if err != nil {
		return fmt.Errorf("Unable to retrieve license from the servers: %w", err)
	} else if lic == "" {
		return fmt.Errorf("Unable to retrieve license from the servers")
	}

	a.logger.Info("successfully retrieved a license from the Consul Enterprise servers")
	_, err = a.baseDeps.LicenseManager.SetLicense(lic)
	if err != nil {
		return fmt.Errorf("error setting the license to the one retrieved from the servers: %w", err)
	}

	// now we start the license monitor to get license updates from the servers.
	return a.startLicenseSync()
}

func (a *Agent) AgentEnterpriseMeta() *acl.EnterpriseMeta {
	return structs.NodeEnterpriseMetaInPartition(acl.PartitionOrDefault(a.config.Partition))
}

func (a *Agent) ListSerfPartitions() ([]string, error) {
	srv, ok := a.delegate.(*consul.Server)
	if !ok {
		return nil, fmt.Errorf("Must be a server to list serf partitions")
	}
	return srv.ListSerfPartitions()
}

func (a *Agent) fillEnterpriseProxyDataSources(ds *proxycfg.DataSources) {
	ds.ExportingPartitions = proxycfgglue.CacheExportingPartitions(a.cache)
}
